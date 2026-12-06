// Package tunnel runs the person's installed tunnel client. It never receives
// pairing codes or Noise keys; only the local HTTP port crosses this boundary.
package tunnel

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Provider string

const (
	Cloudflare Provider = "cloudflare"
	DevTunnel  Provider = "devtunnel"
	Relay      Provider = "relay"
)

func (p Provider) Valid() bool { return p == Cloudflare || p == DevTunnel || p == Relay }

func (p Provider) Name() string {
	switch p {
	case Cloudflare:
		return "Cloudflare Tunnel"
	case DevTunnel:
		return "Microsoft Dev Tunnels"
	case Relay:
		return "Custom Relay"
	}
	return string(p)
}

func (p Provider) Command() string {
	if p == Cloudflare {
		return "cloudflared"
	}
	return "devtunnel"
}

func (p Provider) Docs() string {
	if p == Cloudflare {
		return "https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/downloads/"
	}
	return "https://learn.microsoft.com/azure/developer/dev-tunnels/get-started"
}

func (p Provider) InstallCommand() string {
	if runtime.GOOS == "windows" {
		if p == Cloudflare {
			return "winget install --id Cloudflare.cloudflared --exact"
		}
		return "winget install --id Microsoft.devtunnel --exact"
	}
	if runtime.GOOS == "darwin" {
		if p == Cloudflare {
			return "brew install cloudflared"
		}
		return "brew install --cask devtunnel"
	}
	return ""
}

var (
	ErrMissingCLI     = errors.New("tunnel client is not installed")
	ErrLoginRequired  = errors.New("sign in to Dev Tunnels first")
	ErrStartupTimeout = errors.New("tunnel did not become ready within 90 seconds")
)

// Find also checks per-user install locations: a GUI may have an older PATH
// than the terminal in which the client was just installed.
func Find(p Provider) (string, error) {
	if !p.Valid() {
		return "", fmt.Errorf("unknown tunnel provider %q", p)
	}
	name := p.Command()
	if path, err := exec.LookPath(name); err == nil {
		return path, nil
	}
	var paths []string
	if runtime.GOOS == "windows" {
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			paths = append(paths, filepath.Join(local, "Microsoft", "WinGet", "Links", name+".exe"))
		}
	} else {
		paths = append(paths, "/opt/homebrew/bin/"+name, "/usr/local/bin/"+name)
		if home, err := os.UserHomeDir(); err == nil {
			paths = append(paths, filepath.Join(home, ".devtunnel", "bin", name))
		}
	}
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrMissingCLI, name)
}

func hostArgs(p Provider, port int, config string) []string {
	if p == Cloudflare {
		return []string{"tunnel", "--config", config, "--no-autoupdate", "--url", "http://127.0.0.1:" + strconv.Itoa(port), "--metrics", "127.0.0.1:0"}
	}
	// Carrel authenticates devices itself. The CLI still requires its owner's
	// login. Expiration bounds service-side metadata after a forced exit.
	return []string{"host", "-p", strconv.Itoa(port), "--protocol", "http", "--allow-anonymous", "--expiration", "1h", "--host-header", "unchanged", "--origin-header", "unchanged"}
}

// Run blocks until cancelled or the client exits. ready is called once, off
// the UI thread, after both the public URL and the client's ready message.
func Run(ctx context.Context, p Provider, port int, ready func(string)) error {
	path, err := Find(p)
	if err != nil {
		return err
	}
	if port < 1 || port > 65535 {
		return errors.New("invalid tunnel port")
	}
	if p == DevTunnel {
		checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		out, err := runCommand(checkCtx, path, []string{"user", "show"}, nil)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if strings.Contains(strings.ToLower(out), "not logged in") || strings.Contains(strings.ToLower(out), "not signed in") {
			return fmt.Errorf("%w: %s", ErrLoginRequired, strings.TrimSpace(out))
		}
		if err != nil {
			return fmt.Errorf("check Dev Tunnels login: %w\n%s", err, strings.TrimSpace(out))
		}
	}
	var config string
	if p == Cloudflare {
		// Do not consume the user's named tunnel ingress or config.yml.
		var cleanup func()
		config, cleanup, err = cloudflareConfig()
		if err != nil {
			return err
		}
		defer cleanup()
	}
	return runHost(ctx, path, hostArgs(p, port, config), p, port, 90*time.Second, ready)
}

func runHost(ctx context.Context, path string, args []string, p Provider, port int, timeout time.Duration, ready func(string)) error {
	return runHostWith(ctx, path, args, p, port, timeout, "", nil, ready)
}

func runHostWith(ctx context.Context, path string, args []string, p Provider, port int, timeout time.Duration, base string, env []string, ready func(string)) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := time.AfterFunc(timeout, func() { cancel(ErrStartupTimeout) })
	defer timer.Stop()
	fixed := base != ""
	var connected, announced bool
	out, err := runCommandEnv(ctx, path, args, env, func(line string) {
		if announced {
			return
		}
		if found := publicURL(p, port, line); !fixed && found != "" {
			base = found
		}
		if p == Cloudflare && strings.Contains(line, "Registered tunnel connection") ||
			p == DevTunnel && strings.Contains(line, "Ready to accept connections") {
			connected = true
		}
		if base != "" && connected && ctx.Err() == nil {
			announced = true
			timer.Stop()
			if ready != nil {
				ready(base)
			}
		}
	})
	if ctx.Err() != nil {
		if errors.Is(context.Cause(ctx), ErrStartupTimeout) {
			return fmt.Errorf("%w\n%s", ErrStartupTimeout, strings.TrimSpace(out))
		}
		return context.Cause(ctx)
	}
	if err == nil {
		err = errors.New("tunnel client exited")
	}
	return fmt.Errorf("%w\n%s", err, strings.TrimSpace(out))
}

// Login uses device authorization, so the CLI never opens a browser or waits
// for hidden terminal input. Tokens remain in the CLI's own secure storage.
func Login(ctx context.Context, github bool, progress func(string)) error {
	path, err := Find(DevTunnel)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	args := []string{"user", "login", "-d"}
	if github {
		args = append(args, "-g")
	}
	out, err := runCommand(ctx, path, args, progress)
	if err != nil {
		return fmt.Errorf("%w\n%s", err, strings.TrimSpace(out))
	}
	return nil
}

var urlPattern = regexp.MustCompile(`https://[a-zA-Z0-9._:-]+/?`)
var ansiPattern = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)

func publicURL(p Provider, port int, line string) string {
	for _, raw := range urlPattern.FindAllString(line, -1) {
		u, err := url.Parse(raw)
		if err != nil || u.User != nil || u.Port() != "" {
			continue
		}
		host := strings.ToLower(u.Hostname())
		if p == Cloudflare && strings.HasSuffix(host, ".trycloudflare.com") && strings.Count(host, ".") == 2 {
			return "https://" + host
		}
		if p == DevTunnel && strings.HasSuffix(host, ".devtunnels.ms") && strings.Count(host, ".") == 3 {
			name, _, _ := strings.Cut(host, ".")
			if strings.HasSuffix(name, "-"+strconv.Itoa(port)) {
				return "https://" + host
			}
		}
	}
	return ""
}

// output keeps a bounded tail and line even when a client emits an unbroken
// stream. Both output pipes use the same writer, with serialized callbacks.
const outputLimit = 4096

type output struct {
	mu       sync.Mutex
	tail     string
	line     []byte
	onLine   func(string)
	secrets  []string
	dropping bool
}

func (o *output) Write(b []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, c := range b {
		if c == '\n' || c == '\r' {
			o.flush()
		} else if !o.dropping {
			o.line = append(o.line, c)
			if len(o.line) >= outputLimit {
				// Never split a secret across independently redacted chunks.
				o.dropping, o.line = true, o.line[:0]
			}
		}
	}
	return len(b), nil
}

func (o *output) flush() {
	line := strings.TrimSpace(ansiPattern.ReplaceAllString(string(o.line), ""))
	if o.dropping {
		line, o.dropping = "[output line exceeds limit]", false
	}
	for _, secret := range o.secrets {
		line = strings.ReplaceAll(line, secret, "[redacted]")
	}
	o.line = o.line[:0]
	if line == "" {
		return
	}
	o.tail += line + "\n"
	if len(o.tail) > outputLimit {
		o.tail = o.tail[len(o.tail)-outputLimit:]
	}
	if o.onLine != nil {
		o.onLine(line)
	}
}

func runCommand(ctx context.Context, path string, args []string, onLine func(string)) (string, error) {
	return runCommandEnv(ctx, path, args, nil, onLine)
}

func runCommandEnv(ctx context.Context, path string, args, env []string, onLine func(string)) (string, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	configureProcess(cmd)
	cmd.WaitDelay = 2 * time.Second
	// Do not inherit Cloudflare flags that could select another tunnel or
	// persist its credentials/logs. Proxy and OS environment remain intact.
	for _, env := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(env), "TUNNEL_") && !strings.HasPrefix(env, "NO_COLOR=") {
			cmd.Env = append(cmd.Env, env)
		}
	}
	cmd.Env = append(cmd.Env, "NO_COLOR=1")
	cmd.Env = append(cmd.Env, env...)
	out := &output{onLine: onLine, secrets: commandSecrets(env)}
	cmd.Stdout, cmd.Stderr = out, out
	err := cmd.Run()
	out.flush()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return out.tail, err
}
