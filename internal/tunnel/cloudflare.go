package tunnel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/idna"
)

const (
	CloudflareQuick   = ""
	CloudflareAccount = "account"
	CloudflareToken   = "token"
)

// CloudflareOptions holds the selected route, separate from its secret.
type CloudflareOptions struct{ Mode, Tunnel, URL string }

var ErrCloudflareLogin = errors.New("sign in to Cloudflare first")

// CloudflareURL accepts one public HTTPS origin, without paths or secrets.
// The normalized hostname is also passed to route dns and the Host allowlist.
func CloudflareURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" || u.Port() != "" ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errors.New("enter a public HTTPS hostname without a port, path, query or fragment")
	}
	host, err := idna.Lookup.ToASCII(strings.ToLower(strings.TrimSuffix(u.Hostname(), ".")))
	if err != nil || len(host) > 253 || !strings.Contains(host, ".") || net.ParseIP(host) != nil {
		return "", errors.New("enter a public domain name")
	}
	for _, label := range strings.Split(host, ".") {
		if !domainLabel.MatchString(label) {
			return "", errors.New("invalid public domain name")
		}
	}
	return "https://" + host, nil
}

var domainLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func cloudflareName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 || strings.HasPrefix(name, "-") || strings.ContainsAny(name, "\x00\r\n/\\") {
		return "", errors.New("enter a tunnel name or ID")
	}
	return name, nil
}

// An isolated configuration prevents loading unrelated services from an
// existing config.yml. Account credentials still belong to cloudflared.
func cloudflareConfig() (string, func(), error) {
	f, err := os.CreateTemp("", "carrel-cloudflared-*.yml")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.Remove(f.Name()) }
	_, writeErr := f.WriteString("{}\n")
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		cleanup()
		return "", nil, err
	}
	return f.Name(), cleanup, nil
}

func cloudflareArgs(config string) []string {
	return []string{"tunnel", "--config", config, "--no-autoupdate", "--metrics", "127.0.0.1:0"}
}

// RunCloudflare connects a named tunnel. Remote Token routing is configured
// in Cloudflare; it cannot be overridden by a local --url flag.
func RunCloudflare(ctx context.Context, port int, options CloudflareOptions, token string, ready func(string)) error {
	if options.Mode == CloudflareQuick {
		return Run(ctx, Cloudflare, port, ready)
	}
	if options.Mode != CloudflareAccount && options.Mode != CloudflareToken {
		return errors.New("unknown Cloudflare mode")
	}
	if port < 1 || port > 65535 {
		return errors.New("invalid tunnel port")
	}
	base, err := CloudflareURL(options.URL)
	if err != nil {
		return err
	}
	path, err := Find(Cloudflare)
	if err != nil {
		return err
	}
	config, cleanup, err := cloudflareConfig()
	if err != nil {
		return err
	}
	defer cleanup()
	args := append(cloudflareArgs(config), "run")
	var env []string
	if options.Mode == CloudflareAccount {
		name, err := cloudflareName(options.Tunnel)
		if err != nil {
			return err
		}
		args = append(args, "--url", "http://127.0.0.1:"+strconv.Itoa(port), name)
	} else {
		token, err = validToken(token)
		if err != nil {
			return err
		}
		// An explicit child environment keeps the token out of argv and files.
		env = []string{"TUNNEL_TOKEN=" + token}
	}
	return runHostWith(ctx, path, args, Cloudflare, port, 90*time.Second, base, env, ready)
}

func cloudflareCert() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".cloudflared", "cert.pem"), nil
}

// LoginCloudflare lets the official CLI open its authorization page. An
// existing account certificate is reused, never overwritten or removed.
func LoginCloudflare(ctx context.Context, progress func(string)) error {
	path, err := Find(Cloudflare)
	if err != nil {
		return err
	}
	cert, err := cloudflareCert()
	if err != nil {
		return err
	}
	if info, err := os.Stat(cert); err == nil && !info.IsDir() && info.Size() > 0 {
		return nil
	}
	config, cleanup, err := cloudflareConfig()
	if err != nil {
		return err
	}
	defer cleanup()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	out, err := runCommand(ctx, path, append(cloudflareArgs(config), "login"), progress)
	if err != nil {
		return fmt.Errorf("%w\n%s", err, out)
	}
	if info, err := os.Stat(cert); err != nil || info.IsDir() || info.Size() == 0 {
		return ErrCloudflareLogin
	}
	return nil
}

// ConfigureCloudflare changes the account only on an explicit UI action.
// Creation and routing are separate so a DNS error can be retried without
// creating another tunnel; neither command overwrites existing DNS records.
func ConfigureCloudflare(ctx context.Context, options CloudflareOptions, create bool) error {
	base, err := CloudflareURL(options.URL)
	if err != nil {
		return err
	}
	name, err := cloudflareName(options.Tunnel)
	if err != nil {
		return err
	}
	cert, err := cloudflareCert()
	if err != nil {
		return err
	}
	if info, err := os.Stat(cert); err != nil || info.IsDir() || info.Size() == 0 {
		return ErrCloudflareLogin
	}
	path, err := Find(Cloudflare)
	if err != nil {
		return err
	}
	config, cleanup, err := cloudflareConfig()
	if err != nil {
		return err
	}
	defer cleanup()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	args := append(cloudflareArgs(config), "--origincert", cert)
	if create {
		out, err := runCommand(ctx, path, append(args, "create", name), nil)
		if err != nil {
			return fmt.Errorf("%w\n%s", err, out)
		}
	}
	out, err := runCommand(ctx, path, append(args, "route", "dns", name, strings.TrimPrefix(base, "https://")), nil)
	if err != nil {
		if create {
			return fmt.Errorf("tunnel %q was created; retry Bind hostname: %w\n%s", name, err, out)
		}
		return fmt.Errorf("%w\n%s", err, out)
	}
	return nil
}

func commandSecrets(env []string) []string {
	var secrets []string
	for _, entry := range env {
		if token, ok := strings.CutPrefix(entry, "TUNNEL_TOKEN="); ok && token != "" {
			secrets = append(secrets, token)
		}
	}
	return secrets
}
