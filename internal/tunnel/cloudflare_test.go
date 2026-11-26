package tunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Execute the real command/cancellation path with a disposable cloudflared
// stand-in; no account, DNS or browser is touched by these tests.
func TestMain(m *testing.M) {
	if os.Getenv("CARREL_CF_TEST_CLIENT") == "1" {
		fakeCloudflare()
		return
	}
	os.Exit(m.Run())
}

func fakeCloudflare() {
	args := os.Args[1:]
	if path := os.Getenv("CARREL_CF_TRACE"); path != "" {
		f, _ := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if f != nil {
			_ = json.NewEncoder(f).Encode(args)
			f.Close()
		}
	}
	if slices.Contains(args, "login") {
		cert, _ := cloudflareCert()
		_ = os.MkdirAll(filepath.Dir(cert), 0700)
		_ = os.WriteFile(cert, []byte("test account certificate"), 0600)
		fmt.Println("You have successfully logged in.")
		return
	}
	if slices.Contains(args, "create") {
		fmt.Println("Created tunnel")
		return
	}
	if slices.Contains(args, "route") {
		if os.Getenv("CARREL_CF_FAIL_ROUTE") == "1" {
			fmt.Println("DNS record already exists")
			os.Exit(2)
		}
		fmt.Println("Added CNAME")
		return
	}
	if token := os.Getenv("TUNNEL_TOKEN"); token != "" {
		fmt.Fprintln(os.Stderr, "diagnostic token="+token)
	}
	// The selected fixed origin must win over unrelated URLs in diagnostics.
	fmt.Fprintln(os.Stderr, "https://other.trycloudflare.com")
	fmt.Fprintln(os.Stderr, "INF Registered tunnel connection connIndex=0")
	if os.Getenv("CARREL_CF_EXIT") == "1" {
		os.Exit(4)
	}
	for {
		time.Sleep(time.Second)
	}
}

func installFakeCloudflare(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	name := "cloudflared"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(dst, src)
	dst.Close()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CARREL_CF_TEST_CLIENT", "1")
	trace := filepath.Join(dir, "commands.jsonl")
	t.Setenv("CARREL_CF_TRACE", trace)
	return trace
}

func TestCloudflareURL(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{" Carrel.Example.com/ ", "https://carrel.example.com"},
		{"https://carrel.example.com", "https://carrel.example.com"},
		{"", ""}, {"http://carrel.example.com", ""}, {"https://user:secret@example.com", ""},
		{"https://carrel.example.com/path", ""}, {"https://carrel.example.com?token=abc", ""},
		{"https://carrel.example.com/#key", ""}, {"https://127.0.0.1", ""}, {"localhost", ""},
		{"https://carrel.example.com:443", ""}, {"*.example.com", ""},
	} {
		got, err := CloudflareURL(tc.raw)
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("%q: %q %v", tc.raw, got, err)
		}
	}
}

func TestCloudflareTokenStorage(t *testing.T) {
	dir := t.TempDir()
	for _, token := range []string{"test-token-for-storage-one", "replacement-token-for-storage"} {
		if err := SaveToken(dir, token); err != nil {
			t.Fatal(err)
		}
		got, err := LoadToken(dir)
		if err != nil || got != token {
			t.Fatal("token round trip failed", err)
		}
		data, _ := os.ReadFile(filepath.Join(dir, "cloudflare-token"))
		if runtime.GOOS == "windows" && bytes.Contains(data, []byte(token)) {
			t.Fatal("plaintext token on Windows")
		}
		if runtime.GOOS != "windows" {
			info, _ := os.Stat(filepath.Join(dir, "cloudflare-token"))
			if info.Mode().Perm()&0077 != 0 {
				t.Fatal("secret file is accessible by other users")
			}
		}
	}
	if err := SaveToken(dir, "cloudflared tunnel run --token abc"); err == nil {
		t.Fatal("accepted command as token")
	}
	if err := os.WriteFile(filepath.Join(dir, "cloudflare-token"), bytes.Repeat([]byte("x"), 17000), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadToken(dir); err == nil {
		t.Fatal("accepted corrupt token")
	}
}

func TestCloudflareAccountAndTokenRun(t *testing.T) {
	for _, mode := range []string{CloudflareAccount, CloudflareToken} {
		t.Run(mode, func(t *testing.T) {
			trace := installFakeCloudflare(t)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			ready, done := make(chan string, 1), make(chan error, 1)
			const token = "test-secret-cloudflare-token"
			go func() {
				done <- RunCloudflare(ctx, 7391, CloudflareOptions{Mode: mode, Tunnel: "my carrel", URL: "https://phone.example.com"}, token, func(base string) { ready <- base })
			}()
			select {
			case base := <-ready:
				if base != "https://phone.example.com" {
					t.Fatal(base)
				}
			case err := <-done:
				t.Fatal(err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			case <-time.After(4 * time.Second):
				t.Fatal("client survived cancellation")
			}
			data, _ := os.ReadFile(trace)
			if bytes.Contains(data, []byte(token)) {
				t.Fatal("token in argv")
			}
			if mode == CloudflareAccount && (!bytes.Contains(data, []byte("http://127.0.0.1:7391")) || !bytes.Contains(data, []byte("my carrel"))) {
				t.Fatal(string(data))
			}
			if mode == CloudflareToken && bytes.Contains(data, []byte("--url")) {
				t.Fatal("overriding remote ingress")
			}
			var args []string
			_ = json.Unmarshal(bytes.TrimSpace(data), &args)
			i := slices.Index(args, "--config")
			if i < 0 {
				t.Fatal("shared config")
			}
			if _, err := os.Stat(args[i+1]); !os.IsNotExist(err) {
				t.Fatal("temporary config remained")
			}
		})
	}
}

func TestCloudflareSecretRedaction(t *testing.T) {
	installFakeCloudflare(t)
	t.Setenv("CARREL_CF_EXIT", "1")
	const token = "a-token-that-must-not-be-logged"
	err := RunCloudflare(context.Background(), 7391, CloudflareOptions{Mode: CloudflareToken, URL: "phone.example.com"}, token, nil)
	if err == nil || strings.Contains(err.Error(), token) || !strings.Contains(err.Error(), "[redacted]") {
		t.Fatal("unsafe client error")
	}
	var shown []string
	o := output{secrets: []string{token}, onLine: func(s string) { shown = append(shown, s) }}
	_, _ = o.Write([]byte(strings.Repeat("x", outputLimit-10) + token + "\n"))
	if len(shown) != 1 || shown[0] != "[output line exceeds limit]" {
		t.Fatal("secret split across bounded output")
	}
}

func TestCloudflareLoginAndConfigure(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows isolated profile integration")
	}
	trace := installFakeCloudflare(t)
	t.Setenv("USERPROFILE", t.TempDir())
	options := CloudflareOptions{Mode: CloudflareAccount, Tunnel: "carrel", URL: "phone.example.com"}
	if err := ConfigureCloudflare(context.Background(), options, true); !errors.Is(err, ErrCloudflareLogin) {
		t.Fatal(err)
	}
	if err := LoginCloudflare(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if err := LoginCloudflare(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CARREL_CF_FAIL_ROUTE", "1")
	if err := ConfigureCloudflare(context.Background(), options, true); err == nil || !strings.Contains(err.Error(), "was created") {
		t.Fatal(err)
	}
	t.Setenv("CARREL_CF_FAIL_ROUTE", "")
	if err := ConfigureCloudflare(context.Background(), options, false); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(trace)
	if bytes.Count(data, []byte(`"login"`)) != 1 || bytes.Count(data, []byte(`"create"`)) != 1 || bytes.Contains(data, []byte("overwrite-dns")) {
		t.Fatal(string(data))
	}
}
