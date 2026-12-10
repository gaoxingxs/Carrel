package remote

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPhoneAssetsCompressionAndValidation(t *testing.T) {
	s, _ := start(t)
	handler := s.handler()
	get := func(method, name, coding, etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1/"+name, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Accept-Encoding", coding)
		r.Header.Set("If-None-Match", etag)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	plain := get("GET", "xterm.js", "", "")
	packed := get("GET", "xterm.js", "gzip", "")
	if plain.Code != 200 || packed.Code != 200 || packed.Header().Get("Content-Encoding") != "gzip" || packed.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("asset response: %d %v", packed.Code, packed.Header())
	}
	if packed.Body.Len() >= plain.Body.Len()/2 {
		t.Fatalf("terminal script not substantially compressed: %d -> %d", plain.Body.Len(), packed.Body.Len())
	}
	zr, err := gzip.NewReader(bytes.NewReader(packed.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil || !bytes.Equal(decoded, plain.Body.Bytes()) {
		t.Fatal("compressed script differs from embedded source", err)
	}
	for _, response := range []*httptest.ResponseRecorder{plain, packed} {
		coding := response.Header().Get("Content-Encoding")
		etag := response.Header().Get("ETag")
		if etag == "" || response.Header().Get("Cache-Control") != "no-cache" {
			t.Fatal("missing revalidation headers")
		}
		cached := get("GET", "xterm.js", coding, etag)
		if cached.Code != http.StatusNotModified || cached.Body.Len() != 0 {
			t.Fatal("unchanged asset was retransmitted", cached.Code)
		}
		stale := get("GET", "xterm.js", coding, `"previous-build"`)
		if stale.Code != http.StatusOK || stale.Body.Len() == 0 {
			t.Fatal("changed asset was not refreshed")
		}
		head := get("HEAD", "xterm.js", coding, "")
		if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("ETag") != etag {
			t.Fatal("invalid HEAD response")
		}
	}
	if plain.Header().Get("ETag") == packed.Header().Get("ETag") {
		t.Fatal("representations share a strong ETag")
	}
	for _, coding := range []string{"gzip;q=0", "br", "gzip;q=0, *;q=1", "gzip;q=invalid"} {
		if r := get("GET", "xterm.js", coding, ""); r.Header().Get("Content-Encoding") != "" || !bytes.Equal(r.Body.Bytes(), plain.Body.Bytes()) {
			t.Fatal("ignored encoding negotiation", coding)
		}
	}
	if r := get("GET", "xterm.js?retry=1", "gzip", ""); r.Code != http.StatusOK {
		t.Fatal("lazy-load retry failed")
	}
	if r := get("GET", "_headers", "", ""); r.Code != http.StatusNotFound {
		t.Fatalf("_headers should not be served by embedded server: %d", r.Code)
	}
	t.Logf("terminal module: %d -> %d bytes", plain.Body.Len(), packed.Body.Len())
}

func TestSameSiteAllowedOrigins(t *testing.T) {
	s, _ := start(t)
	s.SetAllowedOrigins([]string{"https://carrel-web.pages.dev/", "https://*", "invalid-origin"})

	check := func(origin string) bool {
		r := httptest.NewRequest("GET", "http://127.0.0.1/ws", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		return s.sameSite(r)
	}
	if !check("") || !check("http://127.0.0.1:7391") || !check("https://carrel-web.pages.dev") {
		t.Fatal("expected same-host and allowlisted origins to be permitted")
	}
	if check("https://evil.example.com") || check("http://carrel-web.pages.dev") {
		t.Fatal("unlisted origin must be rejected")
	}
}
