package remote

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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
	var bundleName string
	for name, a := range phoneAssets() {
		if strings.HasSuffix(name, ".js") && len(a.data) > 50_000 {
			bundleName = name
			break
		}
	}
	if bundleName == "" {
		t.Fatal("expected a compiled JS bundle in embedded web/dist")
	}
	if r := get("GET", "", "", ""); r.Code != http.StatusOK || !bytes.Contains(r.Body.Bytes(), []byte("<!doctype html>")) && !bytes.Contains(r.Body.Bytes(), []byte("<!DOCTYPE html>")) {
		t.Fatalf("root index.html response: %d", r.Code)
	}
	plain := get("GET", bundleName, "", "")
	packed := get("GET", bundleName, "gzip", "")
	if plain.Code != 200 || packed.Code != 200 || packed.Header().Get("Content-Encoding") != "gzip" || packed.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("asset response: %d %v", packed.Code, packed.Header())
	}
	if packed.Body.Len() >= plain.Body.Len()/2 {
		t.Fatalf("bundle not substantially compressed: %d -> %d", plain.Body.Len(), packed.Body.Len())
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
		cached := get("GET", bundleName, coding, etag)
		if cached.Code != http.StatusNotModified || cached.Body.Len() != 0 {
			t.Fatal("unchanged asset was retransmitted", cached.Code)
		}
		stale := get("GET", bundleName, coding, `"previous-build"`)
		if stale.Code != http.StatusOK || stale.Body.Len() == 0 {
			t.Fatal("changed asset was not refreshed")
		}
		head := get("HEAD", bundleName, coding, "")
		if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("ETag") != etag {
			t.Fatal("invalid HEAD response")
		}
	}
	if plain.Header().Get("ETag") == packed.Header().Get("ETag") {
		t.Fatal("representations share a strong ETag")
	}
	for _, coding := range []string{"gzip;q=0", "br", "gzip;q=0, *;q=1", "gzip;q=invalid"} {
		if r := get("GET", bundleName, coding, ""); r.Header().Get("Content-Encoding") != "" || !bytes.Equal(r.Body.Bytes(), plain.Body.Bytes()) {
			t.Fatal("ignored encoding negotiation", coding)
		}
	}
	if r := get("GET", "_headers", "", ""); r.Code != http.StatusNotFound {
		t.Fatalf("_headers should not be served by embedded server: %d", r.Code)
	}
	t.Logf("web bundle %s: %d -> %d bytes", bundleName, plain.Body.Len(), packed.Body.Len())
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
