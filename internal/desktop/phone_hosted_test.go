package desktop

import (
	"strings"
	"testing"

	"carrel/internal/remote"
)

func TestPhoneHostedWebShellLinkAndValidation(t *testing.T) {
	a := &App{}
	srv, err := remote.Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	a.phone.srv = srv
	a.state.Phone.WebShellURL = "https://carrel-web.pages.dev/"
	a.state.Phone.Address = "https://desk-a.example.com:8443"

	link := a.phonePairingLink()
	if !strings.HasPrefix(link, "https://carrel-web.pages.dev/#") {
		t.Fatalf("expected hosted link, got %s", link)
	}
	pair, err := remote.ParsePairingLink(link)
	if err != nil || pair.Endpoint != "https://desk-a.example.com:8443" {
		t.Fatalf("parsed hosted link = %+v, err = %v", pair, err)
	}

	// Plain HTTP LAN addresses must fall back to embedded links so browsers do not block ws:// from https://.
	a.state.Phone.Address = "http://192.168.1.50:7391"
	lanLink := a.phonePairingLink()
	if !strings.HasPrefix(lanLink, "http://192.168.1.50:7391/#") {
		t.Fatalf("expected embedded LAN fallback, got %s", lanLink)
	}

	if _, err := normalizeWebShellOrigin("http://example.com"); err == nil {
		t.Fatal("non-localhost http:// web shell must be rejected")
	}
	if norm, err := normalizeWebShellOrigin("http://localhost:8788/"); err != nil || norm != "http://localhost:8788" {
		t.Fatalf("localhost dev web shell should be accepted, got %q %v", norm, err)
	}
}
