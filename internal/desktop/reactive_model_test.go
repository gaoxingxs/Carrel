package desktop

import (
	"strings"
	"testing"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

func TestModelActionReadsChangedInputAndPreservesExternalEdits(t *testing.T) {
	ui.TakeTurn(t)
	selected, observed := "one", ""
	var model *viewModel
	tt := ui.NewTester(func() {
		model = currentModel()
		ui.Column().Children(func() {
			dropdown("choice", &selected, []string{"one", "two"}).Label("Choice").OnChange(modelAction(func() { observed = selected }))
			ui.Button("External change").OnClick(modelAction(func() { selected = "one" }))
		})
	}, 300, 160)
	defer tt.Close()
	if err := tt.Click("Choice"); err != nil {
		t.Fatal(err)
	}
	option, ok := tt.AccessByRole(ui.RoleListItem, "two")
	if !ok {
		t.Fatal("missing second option")
	}
	tt.ClickAt(option.Bounds.Center())
	if selected != "two" || observed != "two" {
		t.Fatalf("OnChange saw stale selection: model=%q observed=%q", selected, observed)
	}
	if err := tt.Click("External change"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	model.publish()
	tt.Frame()
	if selected != "one" || !tt.HasText("one") {
		t.Fatalf("external model edit was overwritten: %q", selected)
	}
	assertReactive(t, tt)
}

func assertReactive(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if got := tt.Untracked(); len(got) != 0 {
		t.Errorf("untracked: %v", got)
	}
	if got := tt.StaticEffects(); len(got) != 0 {
		t.Errorf("static effects: %v", got)
	}
	if got := tt.OwnedWrites(); len(got) != 0 {
		t.Errorf("owned writes: %v", got)
	}
}

func TestRetainedWindowDiagnostics(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1280, 800)
	assertReactive(t, tt)
	a.showTasks()
	publishFrame(tt)
	assertReactive(t, tt)
	a.openSettingsAt(settingsAppearance)
	publishFrame(tt)
	assertReactive(t, tt)
}

func TestRetainedChatThemePreservesComposer(t *testing.T) {
	ui.TakeTurn(t)
	a, id, _ := chatFixture(t, 2)
	tt := newTester(t, a.view, 1200, 900)
	v := waitChat(t, a, id, tt, 2)
	click(t, tt, T("Message"))
	tt.Type("draft")

	for _, theme := range []string{"dark", "light"} {
		tt.Key(ui.Shift, ui.KeyLeft)
		a.state.Theme = theme
		publishFrame(tt)
		after, ok := tt.AccessNamed(T("Message"))
		if !ok || !after.Focused {
			t.Fatal("theme replaced the composer")
		}
		tt.Type("!")
		tt.Frame()
		assertReactive(t, tt)
	}
	if v.draft != "draf!" {
		t.Fatalf("focus or draft lost: %q", v.draft)
	}
}

func TestRetainedDeviceMetadataPreservesComposer(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1100, 800)
	server, _ := chatDeviceServer(t, "Retained")
	pairDeviceUI(t, a, tt, server)
	chat := openDeviceChat(t, a, tt, "Retained")
	typeField(t, tt, T("Message remote session"), "draft")
	tt.Key(ui.Shift, ui.KeyLeft)
	v := a.deviceView()
	a.post(func() {
		for i := range v.entries {
			if v.entries[i].ID == chat.id {
				v.entries[i].Name = "Renamed remote session"
			}
		}
		v.rebuildRows()
	})
	tt.Frame()
	if !tt.HasText("Renamed remote session") {
		t.Fatal("remote metadata did not update")
	}
	tt.Type("!")
	tt.Frame()
	if chat.draft != "draf!" {
		t.Fatalf("remote metadata reset focus/selection: %q", chat.draft)
	}
	assertReactive(t, tt)
}

func TestProductionTerminalKeysPreserveApplicationAndShellInput(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: "keys", Name: "Keys", Root: t.TempDir()}
	a.state.Projects, a.state.ActiveProject = []workspace.Project{p}, p.ID
	id := "keys-terminal"
	conn := &echoConn{out: make(chan []byte, 16), done: make(chan struct{})}
	live := &liveSession{Running: true}
	term, err := a.newTerminal(id, live, terminal.Options{Conn: conn, NoBlink: true})
	if err != nil {
		t.Fatal(err)
	}
	live.Term, a.live[id] = term, live
	a.terminals = []workspace.Session{{ID: id, ProjectID: p.ID, Agent: "Shell", Name: "Keys"}}
	a.state.ActiveSession = id
	a.focused = true
	tt := newTester(t, a.view, 1200, 800)
	tt.Key(0, ui.KeyA)
	tt.Key(ui.Ctrl, ui.KeyC)
	deadline := time.Now().Add(time.Second)
	for {
		conn.mu.Lock()
		data := conn.typed.String()
		conn.mu.Unlock()
		if strings.Contains(data, "\x03") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Ctrl+C did not reach the terminal: %q", data)
		}
		time.Sleep(time.Millisecond)
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	if !a.settingsOpen {
		t.Fatal("terminal swallowed the settings shortcut")
	}
	if live.lastInput.IsZero() {
		t.Fatal("terminal activity callback was lost")
	}
	assertReactive(t, tt)
}

func TestModelPublicationKeepsInputMounted(t *testing.T) {
	ui.TakeTurn(t)
	text := "before"
	mounts := 0
	var model *viewModel
	tt := ui.NewTester(func() {
		model = currentModel()
		mounts++
		ui.Column().Children(func() {
			ui.TextInput(bindField(&text)).Label("Draft")
			ui.Text(modelValue(func() string { return text }))
		})
	}, 300, 100)
	defer tt.Close()
	text = "after"
	model.publish()
	tt.Frame()
	if !tt.HasText("after") || mounts != 1 {
		t.Fatalf("model update lost or remounted: mounts=%d texts=%v", mounts, tt.Texts())
	}
	if err := tt.Click("Draft"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("edited")
	tt.Frame()
	if text != "edited" || mounts != 1 {
		t.Fatalf("input did not update the model in place: text=%q mounts=%d", text, mounts)
	}
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("untracked: %v", got)
	}
	if got := tt.StaticEffects(); len(got) != 0 {
		t.Fatalf("static effects: %v", got)
	}
	if got := tt.OwnedWrites(); len(got) != 0 {
		t.Fatalf("owned writes: %v", got)
	}
}

func TestModelWindowCleanup(t *testing.T) {
	ui.TakeTurn(t)
	before := len(windowModels)
	var model *viewModel
	tt := ui.NewTester(func() { model = currentModel(); ui.Text("window") }, 100, 100)
	tt.Close()
	model.publish()
	if !model.closed || len(windowModels) != before {
		t.Fatalf("closed window retained model: closed=%v count=%d", model.closed, len(windowModels))
	}
}
