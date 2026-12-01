package remote

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"carrel/internal/agentapi"

	"rsc.io/qr"
)

func TestPhoneDeviceDirectory(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is unavailable")
	}
	if out, err := exec.Command(node, "testdata/devices.mjs").CombinedOutput(); err != nil {
		t.Fatalf("phone device directory: %v\n%s", err, out)
	}
}

func TestPhoneNoiseLimits(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	if out, err := exec.Command(node, "testdata/noise-limits.mjs").CombinedOutput(); err != nil {
		t.Fatalf("Noise limits: %v\n%s", err, out)
	}
}

func TestPhoneSessionClient(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	var cases []any
	for _, op := range []Operation{{Action: "create", Project: "p", Checkout: "c", Agent: "Shell"}, {Action: "stop", SessionID: "中文<>&\u2028\u2029", RunID: "run"}, {Action: "resume", SessionID: "s"}} {
		cases = append(cases, []any{op, op.Digest()})
	}
	data, _ := json.Marshal(cases)
	path := filepath.Join(t.TempDir(), "digests.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, "testdata/session-client.mjs", path).CombinedOutput(); err != nil {
		t.Fatalf("session client: %v\n%s", err, out)
	}
}

func TestPhoneNotificationRouting(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	if out, err := exec.Command(node, "testdata/notification.mjs").CombinedOutput(); err != nil {
		t.Fatalf("notification routing: %v\n%s", err, out)
	}
}

func TestPhonePushState(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	if out, err := exec.Command(node, "testdata/push.mjs").CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
}

func TestPhoneViewState(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is unavailable")
	}
	if out, err := exec.Command(node, "testdata/view-state.mjs").CombinedOutput(); err != nil {
		t.Fatalf("phone view state: %v\n%s", err, out)
	}
}

func TestPhoneDeviceQR(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is unavailable")
	}
	key := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	var fixtures []map[string]any
	for i, text := range []string{
		"http://127.0.0.1:9763/#k=" + key + "&c=012345",
		"javascript:alert(1)",
		"http://127.0.0.1:9763/#k=" + key + "&c=bad",
	} {
		code, err := qr.Encode(text, qr.M)
		if err != nil {
			t.Fatal(err)
		}
		const scale, border = 4, 4
		size := (code.Size + 2*border) * scale
		pixels := make([]byte, size*size*4)
		for y := range size {
			for x := range size {
				c := byte(255)
				qx, qy := x/scale-border, y/scale-border
				if qx >= 0 && qy >= 0 && qx < code.Size && qy < code.Size && code.Black(qx, qy) {
					c = 0
				}
				at := 4 * (y*size + x)
				pixels[at], pixels[at+1], pixels[at+2], pixels[at+3] = c, c, c, 255
			}
		}
		fixtures = append(fixtures, map[string]any{"pixels": pixels, "size": size, "text": text, "valid": i == 0})
	}
	data, _ := json.Marshal(fixtures)
	path := filepath.Join(t.TempDir(), "qr-pixels.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, "testdata/device-scan.mjs", path).CombinedOutput(); err != nil {
		t.Fatalf("phone QR: %v\n%s", err, out)
	}
}

type phoneBrowserHost struct{ *fakeHost }

func (h *phoneBrowserHost) Watch(string) (Watcher, error) { return nil, nil }

func (h *phoneBrowserHost) Message(ctx context.Context, id, message string, allowed func() bool) error {
	if !allowed() {
		return ErrAccessDenied
	}
	if err := h.Type(id, []byte(message)); err != nil {
		return err
	}
	// A real write has completed, but the reply can be lost to a navigation.
	select {
	case <-time.After(time.Second):
	case <-ctx.Done():
	}
	return nil
}

// Opt-in, two isolated origins for actual browser navigation. It never starts
// an agent or touches an existing Carrel data directory. Signal files control
// only these fixture servers; ordinary test runs do not keep a service open.
func TestPhoneDeviceBrowserFixture(t *testing.T) {
	dir := os.Getenv("CARREL_PHONE_BROWSER_FIXTURE")
	if dir == "" {
		t.Skip("interactive browser fixture")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var servers []*Server
	var hosts []*fakeHost
	var lifecycle []*phoneLifecycleBrowserHost
	var links []string
	for _, name := range []string{"Alpha", "Beta"} {
		s, _ := start(t)
		s.SetInfo(Info{Name: name, Lang: "zh"})
		h := &fakeHost{screen: name, path: filepath.Join(t.TempDir(), "session.jsonl")}
		if err := os.WriteFile(h.path, []byte(piLines), 0600); err != nil {
			t.Fatal(err)
		}
		hosts = append(hosts, h)
		lh := &phoneLifecycleBrowserHost{phoneBrowserHost: &phoneBrowserHost{h}, name: name, entries: []DirectoryEntry{
			{Kind: "project", ID: "p1", Name: name + " project"},
			{Kind: "checkout", ID: "checkout", Project: "p1", Name: "main", Launch: []string{"Shell", "Pi"}},
			{Kind: "session", ID: "a1", Project: "p1", Checkout: "checkout", Name: name + " session", Agent: "Pi", State: "running", RunID: "run", TerminalID: "a1", Terminal: "preview", Chat: true},
			{Kind: "session", ID: "history", Project: "p1", Checkout: "checkout", Name: name + " history", Agent: "Shell", State: "stopped", Terminal: "snapshot", Resume: "restart"},
		}}
		lifecycle = append(lifecycle, lh)
		s.SetHost(lh)
		s.SetBoard(Board{Projects: []Project{{ID: "p1", Name: name + " project"}}, Agents: []Agent{{ID: "a1", Name: name + " session", ProjectID: "p1", Group: 2, Since: time.Now().UnixMilli(), Capabilities: agentapi.Capabilities{Conversation: true}}}})
		servers = append(servers, s)
		links = append(links, s.Link("http://"+s.Addr()))
	}
	data, _ := json.Marshal(links)
	if err := os.WriteFile(filepath.Join(dir, "links.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Log("browser fixtures ready")
	timer := time.NewTimer(12 * time.Minute)
	defer timer.Stop()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	stoppedA := false
	for {
		select {
		case <-timer.C:
			t.Fatal("browser fixture timed out")
		case <-ticker.C:
			var operations [][]Operation
			for _, h := range lifecycle {
				h.mu.Lock()
				operations = append(operations, slices.Clone(h.operations))
				h.mu.Unlock()
			}
			ops, _ := json.Marshal(operations)
			_ = os.WriteFile(filepath.Join(dir, "operations.json"), ops, 0600)
			if _, err := os.Stat(filepath.Join(dir, "watch-a")); err == nil {
				for _, d := range servers[0].Devices() {
					_ = servers[0].SetRole(d.ID, RoleWatch)
				}
			}
			var counts []int
			for _, h := range hosts {
				h.mu.Lock()
				counts = append(counts, len(h.typed))
				h.mu.Unlock()
			}
			activity, _ := json.Marshal(counts)
			if err := os.WriteFile(filepath.Join(dir, "activity.json"), activity, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(dir, "stop-all")); err == nil {
				return
			}
			if !stoppedA {
				if _, err := os.Stat(filepath.Join(dir, "stop-a")); err == nil {
					servers[0].Stop()
					stoppedA = true
				}
			}
		}
	}
}
