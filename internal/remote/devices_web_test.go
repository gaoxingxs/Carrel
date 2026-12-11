package remote

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"carrel/internal/agentapi"
)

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
