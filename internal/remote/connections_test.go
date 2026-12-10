package remote

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"carrel/internal/datadir"
	"carrel/internal/workspace"
)

func TestPairingLinkAndEndpointValidation(t *testing.T) {
	s, _ := start(t)
	pair, err := ParsePairingLink(s.Link("http://" + s.Addr()))
	if err != nil || pair.Endpoint != "http://"+s.Addr() || !bytes.Equal(pair.PublicKey, s.PublicKey()) || len(pair.Code) != 6 {
		t.Fatalf("pairing: %+v %v", pair, err)
	}
	for input, want := range map[string]string{"https://EXAMPLE.com:443/": "https://example.com", "http://LOCALHOST:80": "http://localhost", "http://[::1]:7391/": "http://[::1]:7391", "http://192.168.1.2:7391": "http://192.168.1.2:7391"} {
		if got, err := NormalizeEndpoint(input); err != nil || got != want {
			t.Errorf("%s: %q %v", input, got, err)
		}
	}
	for _, input := range []string{"javascript:alert(1)", "file:///tmp", "http://user@host", "https://host/path", "https://host?token=invalid", "https://host?", "https://host#code", "https://host:", "https://host:65536", "http://host:0", "http://", "http://a\\b"} {
		if _, err := NormalizeEndpoint(input); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
	for _, origin := range []string{"http://192.168.1.2:7391", "https://pc.tailnet-abc.ts.net", "https://pc.tailnet-abc.ts.net:8443"} {
		link := s.Link(origin)
		u, err := url.Parse(link)
		if err != nil || u.RawQuery != "" || u.Fragment == "" {
			t.Fatalf("pairing credentials outside fragment: %s", origin)
		}
		pair, err := ParsePairingLink(link)
		if err != nil || pair.Endpoint != origin || !bytes.Equal(pair.PublicKey, s.PublicKey()) {
			t.Fatalf("custom origin: %+v %v", pair, err)
		}
	}
	key := base64.RawURLEncoding.EncodeToString(s.PublicKey())
	for _, fragment := range []string{"k=" + key, "k=bad&c=123456", "k=" + key + "&k=" + key + "&c=123456", "k=" + key + "&c=abcdef", "k=" + key + "&c=12345", "k=" + key + "&c=123456&e=bad", "k=" + key + "&c=123456&e=https://a.com&e=https://b.com"} {
		if _, err := ParsePairingLink("http://localhost/#" + fragment); err == nil {
			t.Errorf("accepted malformed pairing %q", fragment)
		}
	}
	hosted := s.HostedLink("https://carrel-web.pages.dev/", "https://desk.example.com:8443/")
	if !strings.HasPrefix(hosted, "https://carrel-web.pages.dev/#") {
		t.Fatalf("hosted link: %s", hosted)
	}
	pairHosted, err := ParsePairingLink(hosted)
	if err != nil || pairHosted.Endpoint != "https://desk.example.com:8443" || !bytes.Equal(pairHosted.PublicKey, s.PublicKey()) {
		t.Fatalf("parsed hosted link: %+v %v", pairHosted, err)
	}
	lanFallback := s.HostedLink("https://carrel-web.pages.dev/", "http://192.168.1.2:7391")
	if !strings.HasPrefix(lanFallback, "http://192.168.1.2:7391/#") {
		t.Fatalf("LAN link should stay embedded: %s", lanFallback)
	}
}

func TestConnectionsPersistAndPinHostIdentity(t *testing.T) {
	dir := t.TempDir()
	c, err := OpenConnections(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "connections")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("empty store wrote files")
	}
	serverKey := newDeviceKey(t).Public
	clientKey, err := c.PairingIdentity(serverKey)
	if err != nil {
		t.Fatal(err)
	}
	target := Target{Name: "desk", Endpoint: "https://EXAMPLE.com:443", PublicKey: serverKey}
	if err := c.Remember(target, serverKey); err != nil {
		t.Fatal(err)
	}
	again, err := OpenConnections(dir)
	if err != nil {
		t.Fatal(err)
	}
	list := again.List()
	if len(list) != 1 || list[0].Endpoint != "https://example.com" || list[0].ID != HostIdentity(serverKey) {
		t.Fatalf("saved %+v", list)
	}
	key, err := again.Identity(list[0].ID)
	if err != nil || !bytes.Equal(key.Private, clientKey.Private) {
		t.Fatal("client identity changed", err)
	}
	metadata, _ := os.ReadFile(filepath.Join(c.dir, "connections.json"))
	if bytes.Contains(metadata, []byte(base64.StdEncoding.EncodeToString(clientKey.Private))) || bytes.Contains(metadata, []byte(base64.RawURLEncoding.EncodeToString(clientKey.Private))) {
		t.Fatal("private key in metadata")
	}
	keyFile, _ := os.ReadFile(c.keyPath(list[0].ID))
	if runtime.GOOS == "windows" && bytes.Contains(keyFile, clientKey.Private) {
		t.Fatal("Windows private key is not protected")
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(c.keyPath(list[0].ID))
		if info.Mode().Perm() != 0600 {
			t.Fatal("private key permissions", info.Mode())
		}
	}
	target = list[0]
	target.Endpoint = "https://new.example.com"
	if err := again.Remember(target, newDeviceKey(t).Public); !errors.Is(err, ErrHostIdentityChanged) {
		t.Fatal("wrong host accepted", err)
	}
	if again.List()[0].Endpoint != "https://example.com" {
		t.Fatal("failed update changed saved endpoint")
	}
	if err := again.Remember(target, serverKey); err != nil {
		t.Fatal(err)
	}
	if len(again.List()) != 1 || again.List()[0].Endpoint != target.Endpoint {
		t.Fatal("address update duplicated device")
	}
	// Returned records cannot mutate the pinned key through shared slices.
	list = again.List()
	list[0].PublicKey[0] ^= 0xff
	if !bytes.Equal(again.List()[0].PublicKey, serverKey) {
		t.Fatal("returned key aliases stored key")
	}
	other := newDeviceKey(t).Public
	if _, err := again.PairingIdentity(other); err != nil {
		t.Fatal(err)
	}
	if err := again.Remember(Target{PublicKey: other, Endpoint: target.Endpoint}, other); !errors.Is(err, ErrHostIdentityChanged) {
		t.Fatal("endpoint silently reassigned", err)
	}
	if err := again.Forget(target.ID); err != nil {
		t.Fatal(err)
	}
	if len(again.List()) != 0 {
		t.Fatal("connection retained")
	}
}

func TestConnectionsPreserveDamagedData(t *testing.T) {
	for _, data := range []string{"{", `{"version":2}`, `{"version":1,"targets":[{"id":"../escape"}]}`, strings.Repeat("x", (1<<20)+1)} {
		dir := t.TempDir()
		path := filepath.Join(dir, "connections", "connections.json")
		if err := writeFile(path, []byte(data)); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenConnections(dir); err == nil {
			t.Fatal("damaged records accepted")
		}
		kept, _ := os.ReadFile(path)
		if string(kept) != data {
			t.Fatal("damaged data was replaced")
		}
	}
	c, err := OpenConnections(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	public := newDeviceKey(t).Public
	if _, err := c.PairingIdentity(public); err != nil {
		t.Fatal(err)
	}
	if err := c.Remember(Target{Endpoint: "http://localhost:7391", PublicKey: public}, public); err != nil {
		t.Fatal(err)
	}
	id := HostIdentity(public)
	for _, missing := range []bool{false, true} {
		if missing {
			if err := os.Remove(c.keyPath(id)); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := os.WriteFile(c.keyPath(id), []byte("broken-key"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := c.PairingIdentity(public); err == nil {
			t.Fatal("broken/missing saved key replaced")
		}
	}
	if _, err := c.Identity("../escape"); err == nil {
		t.Fatal("key path traversal accepted")
	}
	// A syntactically valid record must not be allowed to reference another key.
	file := connectionRecord{Version: 1, Targets: c.List()}
	file.Targets[0].ClientKey = "../escape"
	data, _ := json.Marshal(file)
	if err := writeFile(filepath.Join(c.dir, "connections.json"), data); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenConnections(filepath.Dir(c.dir)); err == nil {
		t.Fatal("unsafe key reference accepted")
	}
}

func TestConnectionsSurviveDataDirectoryMigration(t *testing.T) {
	s, _ := start(t)
	source, target := t.TempDir(), t.TempDir()
	source, err := filepath.EvalSymlinks(source)
	if err != nil {
		t.Fatal(err)
	}
	target, err = filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatal(err)
	}
	store, state, err := workspace.OpenStore(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
	c, err := OpenConnections(source)
	if err != nil {
		t.Fatal(err)
	}
	key, err := c.PairingIdentity(s.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	code, _ := s.Code()
	p, err := dial(t, s, s.PublicKey(), key, hello{V: 1, Code: code})
	if err != nil {
		t.Fatal(err)
	}
	p.ws.CloseNow()
	if err := c.Remember(Target{Name: "test host", Endpoint: "http://" + s.Addr(), PublicKey: s.PublicKey()}, s.PublicKey()); err != nil {
		t.Fatal(err)
	}
	if _, err := datadir.Schedule(source, source, target, datadir.KeepWorktrees); err != nil {
		t.Fatal(err)
	}
	dir, warning, err := datadir.Resolve(context.Background(), source)
	if err != nil || warning != "" || dir != target {
		t.Fatalf("migration: %s %s %v", dir, warning, err)
	}
	moved, err := OpenConnections(dir)
	if err != nil || len(moved.List()) != 1 {
		t.Fatal("connection lost", err)
	}
	restored, err := moved.Identity(HostIdentity(s.PublicKey()))
	if err != nil || !bytes.Equal(key.Private, restored.Private) {
		t.Fatal("identity lost", err)
	}
	p, err = dial(t, s, s.PublicKey(), restored, hello{V: 1})
	if err != nil {
		t.Fatal("migrated identity no longer authorized", err)
	}
	p.ws.CloseNow()
	if _, err := c.Identity(HostIdentity(s.PublicKey())); err != nil {
		t.Fatal("source identity removed", err)
	}
}
