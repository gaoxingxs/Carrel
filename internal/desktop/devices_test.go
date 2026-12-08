package desktop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"carrel/internal/remote"
	"carrel/internal/workspace"
	"github.com/egoist/mygo/ui"
)

type deviceTestHost struct {
	remote.Host
	entries []remote.DirectoryEntry
	reads   atomic.Int32
}

func (h *deviceTestHost) Directory(context.Context) ([]remote.DirectoryEntry, error) {
	h.reads.Add(1)
	return slices.Clone(h.entries), nil
}

func testDeviceServer(t *testing.T, name string, count int) (*remote.Server, *deviceTestHost) {
	t.Helper()
	s, err := remote.Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	h := &deviceTestHost{entries: []remote.DirectoryEntry{
		{Kind: "project", ID: "project", Name: name + " project", Path: "/remote/project"},
		{Kind: "checkout", ID: "checkout", Project: "project", Name: "feature/remote", Path: "/remote/worktree"},
	}}
	for i := range count {
		h.entries = append(h.entries, remote.DirectoryEntry{Kind: "session", ID: fmt.Sprintf("s-%04d", i), Project: "project", Checkout: "checkout", Name: fmt.Sprintf("%s session %04d", name, i), State: "stopped", Path: "/not-a-local-path", Agent: "Shell"})
	}
	s.SetHost(h)
	s.SetInfo(remote.Info{Name: name})
	if err = s.Start("127.0.0.1:0", nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	return s, h
}

func pairDeviceUI(t *testing.T, a *App, tt *ui.Tester, s *remote.Server) string {
	t.Helper()
	waitUI(t, tt, func() bool { return a.devices.loaded })
	click(t, tt, T("Add device"))
	tt.Advance(time.Second)
	typeField(t, tt, T("Pairing link"), s.Link("http://"+s.Addr()))
	click(t, tt, T("Connect"))
	id := remote.HostIdentity(s.PublicKey())
	waitUI(t, tt, func() bool {
		return a.devices.selected == id && a.deviceView() != nil && len(a.deviceView().entries) > 0
	})
	if f := a.devices.form; f.err != "" {
		t.Fatal(f.err)
	}
	return id
}

func selectDeviceUI(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	field, ok := tt.AccessByRole(ui.RolePopUpButton, T("Devices"))
	if !ok {
		t.Fatal("device selector missing")
	}
	tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
	tt.Advance(time.Second)
	option, ok := tt.AccessByRole(ui.RoleListItem, name)
	if !ok {
		t.Fatalf("device option %s missing", name)
	}
	tt.ClickAt(ui.Point{X: option.Bounds.X + option.Bounds.W/2, Y: option.Bounds.Y + option.Bounds.H/2})
}

func TestDeviceNativeNavigationIsolation(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.state.Projects = []workspace.Project{{ID: "project", Name: "LOCAL", Root: t.TempDir()}}
	a.state.Sessions = []workspace.Session{{ID: "s-0000", ProjectID: "project", Name: "LOCAL session"}}
	a.state.ActiveProject, a.state.ActiveSession = "project", "s-0000"
	a.state.SidebarWidth = 252
	projects, sessions := slices.Clone(a.state.Projects), slices.Clone(a.state.Sessions)
	tt := newTester(t, a.view, 1000, 700)
	s1, h1 := testDeviceServer(t, "Alpha", 1000)
	s2, _ := testDeviceServer(t, "Beta", 1)
	id1 := pairDeviceUI(t, a, tt, s1)
	if len(a.deviceView().entries) != 1002 || h1.reads.Load() < 11 {
		t.Fatal("directory did not finish all pages")
	}
	click(t, tt, "Alpha session 0000")
	if a.deviceView().session != "s-0000" {
		t.Fatal("remote selection missing")
	}
	for _, k := range []ui.Key{ui.KeyT, ui.KeyW, ui.KeyO, ui.KeyP, ui.KeyF, ui.KeyR, ui.KeyN} {
		tt.Key(appMod, k)
	}
	if len(a.terminals) != 0 || a.palette.Open || a.sessionForm.Open || a.projectForm.Open {
		t.Fatal("remote shortcuts invoked local actions")
	}
	if _, ok := tt.Find(T("Show or hide the file panel")); ok {
		t.Fatal("local file panel exposed")
	}
	if len(a.chats) != 0 || len(a.live) != 0 {
		t.Fatal("directory allocated conversation or terminal bodies")
	}
	oldRun := a.devices.run
	id2 := pairDeviceUI(t, a, tt, s2)
	select {
	case <-oldRun.done:
	case <-time.After(2 * time.Second):
		t.Fatal("old device worker leaked")
	}
	reads := h1.reads.Load()
	click(t, tt, "Beta session 0000")
	if a.devices.views[id1].session != "s-0000" || a.devices.views[id2].session != "s-0000" {
		t.Fatal("per-host selection lost")
	}
	// Queue an old connection callback after switching; it must not touch Beta.
	delivered := make(chan bool, 1)
	go func() { delivered <- a.postDevice(oldRun, 0, func(v *deviceView) { v.session = "WRONG" }) }()
	publishFrame(tt)
	select {
	case <-delivered:
	case <-time.After(time.Second):
		t.Fatal("cancelled delivery blocked")
	}
	publishFrame(tt)
	if a.deviceView().session != "s-0000" {
		t.Fatal("late event crossed device boundary")
	}
	if h1.reads.Load() != reads {
		t.Fatal("unselected device kept polling")
	}
	selectDeviceUI(t, tt, "Alpha")
	waitUI(t, tt, func() bool { return a.deviceView().state == remote.ConnectionOnline })
	if a.deviceView().session != "s-0000" || !tt.HasText("Alpha session 0000") {
		t.Fatal("saved device selection not restored")
	}
	selectDeviceUI(t, tt, T("This computer"))
	if a.devices.selected != "" || a.state.ActiveProject != "project" || a.state.ActiveSession != "s-0000" || !reflect.DeepEqual(projects, a.state.Projects) || !reflect.DeepEqual(sessions, a.state.Sessions) {
		t.Fatal("remote navigation changed local workspace")
	}
}

func TestDeviceAddressUpdateRemoveAndReopen(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1000, 700)
	s, _ := testDeviceServer(t, "Target", 1)
	id := pairDeviceUI(t, a, tt, s)
	before := a.devices.targets[0]
	wrong, _ := testDeviceServer(t, "Wrong", 1)
	a.editDevice(id)
	a.devices.form.link = "http://" + wrong.Addr()
	a.connectDeviceForm()
	waitUI(t, tt, func() bool { return !a.devices.form.working })
	if a.devices.form.err == "" || a.devices.targets[0].Endpoint != before.Endpoint {
		t.Fatal("wrong identity replaced saved endpoint")
	}
	s.Stop()
	if err := s.Start("127.0.0.1:0", nil); err != nil {
		t.Fatal(err)
	}
	a.editDevice(id)
	a.devices.form.link = "http://" + s.Addr()
	a.connectDeviceForm()
	waitUI(t, tt, func() bool { return !a.devices.busy && !a.devices.form.Open })
	if len(a.devices.targets) != 1 || a.devices.targets[0].ID != id || a.devices.targets[0].Endpoint != "http://"+s.Addr() {
		t.Fatal("verified address was not saved")
	}
	store, err := remote.OpenConnections(a.store.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(store.List(), a.devices.targets) {
		t.Fatal("saved targets did not survive reopen")
	}
	a.editDevice(id)
	publishFrame(tt)
	tt.Advance(time.Second)
	click(t, tt, T("Remove device"))
	waitUI(t, tt, func() bool { return !a.devices.busy })
	if len(a.devices.targets) != 0 || a.devices.selected != "" || len(s.Devices()) != 1 {
		t.Fatal("remove changed host authorization or kept selection")
	}
}

func TestDeviceOfflinePermissionAndNativeLayout(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.state.SidebarWidth = 240
	tt := newTester(t, a.view, 800, 600)
	s, _ := testDeviceServer(t, "Office", 2)
	s.SetPairRole(remote.RoleWatch)
	id := pairDeviceUI(t, a, tt, s)
	click(t, tt, "Office session 0000")
	if !tt.HasText(T("Watch only")) {
		t.Fatal("role missing")
	}
	s.Stop()
	waitUI(t, tt, func() bool { return a.deviceView().state == remote.ConnectionOffline })
	if len(a.deviceView().entries) != 4 || !tt.HasText(T("Last known state")) {
		t.Fatal("offline wiped directory or implied live state")
	}
	for _, theme := range []string{"light", "dark"} {
		for _, size := range [][2]int{{640, 480}, {1100, 720}} {
			a.state.Theme = theme
			view := newTester(t, a.view, float32(size[0]), float32(size[1]))
			view.Advance(time.Second)
			for _, label := range []string{T("Devices"), T("This computer"), T("Edit device")} {
				r, ok := view.Find(label)
				if !ok || r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 || r.X+r.W > float32(size[0])+1 || r.Y+r.H > float32(size[1])+1 {
					t.Fatalf("%s %v clipped %s: %+v", theme, size, label, r)
				}
			}
			if dir := os.Getenv("CARREL_DEVICE_SHOTS"); dir != "" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				shot(t, view, filepath.Join(dir, fmt.Sprintf("device-%s-%d.png", theme, size[0])))
			}
		}
	}
	if a.devices.views[id].session != "s-0000" {
		t.Fatal("offline selection lost")
	}
}

func TestDeviceDirectoryCollectorAndHierarchy(t *testing.T) {
	ui.TakeTurn(t)
	var d deviceDirectory
	if err := d.add(remote.DirectoryPage{Revision: 1, Reset: true, Entries: []remote.DirectoryEntry{{ID: "a"}}, Next: "1"}, 100); err != nil {
		t.Fatal(err)
	}
	if err := d.add(remote.DirectoryPage{Revision: 2, Reset: true, Next: "2"}, 100); err == nil {
		t.Fatal("mixed revisions accepted")
	}
	if err := d.add(remote.DirectoryPage{Revision: 1, Reset: true, Next: "1"}, 100); err == nil {
		t.Fatal("cursor loop accepted")
	}
	if err := d.add(remote.DirectoryPage{Revision: 1, Reset: true}, 16<<20); err == nil {
		t.Fatal("unbounded directory accepted")
	}
	v := &deviceView{folded: map[string]bool{}, session: "temporary"}
	v.applyDirectory(remote.DirectoryPage{Reset: true, Entries: []remote.DirectoryEntry{
		{Kind: "project", ID: "p"}, {Kind: "checkout", ID: "w", Project: "p"},
		{Kind: "session", ID: "temporary", Project: "p", Checkout: "w"}, {Kind: "session", ID: "child", Parent: "temporary", Project: "p", Checkout: "w"},
	}})
	if len(v.rows) != 4 || v.rows[3].depth != 3 {
		t.Fatal("project/worktree/child hierarchy lost")
	}
	v.folded["checkout:w"] = true
	v.rebuildRows()
	if len(v.rows) != 2 {
		t.Fatal("collapse did not hide descendants")
	}
	v.applyDirectory(remote.DirectoryPage{Removed: []remote.DirectoryEntry{{Kind: "session", ID: "temporary"}}, Entries: []remote.DirectoryEntry{{Kind: "session", ID: "bound", Project: "p", Checkout: "w"}}, Bindings: []remote.SessionBinding{{From: "temporary", To: "bound"}}})
	if v.session != "bound" || len(v.entries) != 4 {
		t.Fatal("explicit binding or delta lost")
	}
	v.applyDirectory(remote.DirectoryPage{Reset: true, Entries: []remote.DirectoryEntry{{Kind: "session", ID: "a", Parent: "b"}, {Kind: "session", ID: "b", Parent: "a"}}})
	if len(v.rows) != 2 {
		t.Fatal("cyclic metadata hung or hid sessions")
	}
}

func TestDevicePairingFailureAndLegacyDirectory(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 900, 650)
	waitUI(t, tt, func() bool { return a.devices.loaded })
	s, _ := testDeviceServer(t, "Legacy", 0)
	s.SetHost(nil)
	s.SetBoard(remote.Board{Projects: []remote.Project{{ID: "p", Name: "Legacy project"}}, Agents: []remote.Agent{{ID: "old", ProjectID: "p", Name: "Legacy session", Shell: true}}})
	link := s.Link("http://" + s.Addr())
	s.SetPairRole(remote.RoleWatch) // invalidates the preceding pairing code
	a.editDevice("")
	a.devices.form.link = link
	a.connectDeviceForm()
	waitUI(t, tt, func() bool { return !a.devices.busy })
	if a.devices.form.err == "" || len(a.devices.targets) != 0 || len(s.Devices()) != 0 {
		t.Fatal("invalid pairing created a saved or authorized device")
	}
	a.devices.form.link = s.Link("http://" + s.Addr())
	a.connectDeviceForm()
	waitUI(t, tt, func() bool { return a.deviceView() != nil && len(a.deviceView().entries) == 2 })
	click(t, tt, "Legacy session")
	if !tt.HasText(T("This device only provides running sessions")) || a.deviceView().role != remote.RoleWatch {
		t.Fatal("legacy capability or role was misrepresented")
	}
	if err := s.Remove(s.Devices()[0].ID); err != nil {
		t.Fatal(err)
	}
	waitUI(t, tt, func() bool { return a.deviceView().state == remote.ConnectionRevoked })
	if !tt.HasText(T("Access revoked")) || len(a.devices.targets) != 1 {
		t.Fatal("revocation lost navigation or was presented as normal offline")
	}
}
