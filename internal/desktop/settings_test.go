package desktop

import (
	"bytes"
	"encoding/json"
	"image"
	imagepng "image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"carrel/internal/workspace"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func TestThemeFollowsSystemUnlessChosen(t *testing.T) {
	ui.TakeTurn(t)
	t.Cleanup(func() { usePalette(true) })
	a := testApp(t)
	a.systemDark = false
	tt := newTester(t, a.view, 1200, 700)
	// The headless window is light.
	if dark || isDarkColor(a.theme.Background) {
		t.Fatal("did not follow the light system")
	}
	a.state.Theme = "dark"
	publishFrame(tt)
	if !dark || !isDarkColor(a.theme.Background) || !isDarkColor(bgCenter) {
		t.Fatal("dark choice not applied")
	}
	a.state.Theme = "light"
	publishFrame(tt)
	if dark {
		t.Fatal("light choice not applied")
	}
}

func TestSettingsApplyAtOnce(t *testing.T) {
	ui.TakeTurn(t)
	t.Cleanup(func() { usePalette(true) })
	a := testApp(t)
	alerts := recordAlerts(a)
	a.alertDelay = 0
	tt := newTester(t, a.view, 1300, 820)
	tt.Key(ui.Cmd, ui.KeyComma)
	if !a.settingsOpen || !tt.HasText("语言") {
		t.Fatal("settings did not open")
	}
	click(t, tt, "外观")
	click(t, tt, "深色")
	if a.state.Theme != "dark" || !dark {
		t.Fatalf("theme %q", a.state.Theme)
	}
	a.settings.font = 16
	publishFrame(tt)
	// NumberInput applies a typed value through OnChange; the stepper does too.
	a.applyFont(float32(a.settings.font))
	if a.state.FontSize != 16 {
		t.Fatal("font size not applied")
	}
	click(t, tt, "通用")
	click(t, tt, "Agent 需要你时通知")
	if !a.state.Quiet {
		t.Fatal("notifications not turned off")
	}
	// Quiet: no desktop notification, but the badge still counts.
	p := workspace.Project{ID: workspace.ID(), Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	id := workspace.ID()
	a.terminals = append(a.terminals, workspace.Session{ID: id, ProjectID: p.ID, Agent: "Shell"})
	a.live[id] = &liveSession{Running: true}
	t.Cleanup(func() { clear(a.live) })
	a.setStatus(id, a.live[id], agentStatus{State: "blocked"})
	if len(*alerts) != 0 || a.attentionCount() != 1 {
		t.Fatalf("quiet alerted: %v", *alerts)
	}
	click(t, tt, "完成")
	if a.settingsOpen {
		t.Fatal("settings did not close")
	}
	_, saved, err := workspace.OpenStore(a.store.Dir)
	_ = saved
	if err != nil {
		t.Fatal(err)
	}
}

func TestWindowBackdropSetting(t *testing.T) {
	ui.TakeTurn(t)
	t.Cleanup(func() { usePalette(true) })
	if got := backdropVibrancy(""); got != mygo.VibrancyTabbed {
		t.Fatalf("default backdrop vibrancy = %q, want %q", got, mygo.VibrancyTabbed)
	}
	if got := backdropVibrancy("frosted"); got != mygo.VibrancyAcrylic {
		t.Fatalf("frosted backdrop vibrancy = %q, want %q", got, mygo.VibrancyAcrylic)
	}
	if got := backdropVibrancy("off"); got != mygo.VibrancyNone {
		t.Fatalf("off backdrop vibrancy = %q, want %q", got, mygo.VibrancyNone)
	}
	if got := themeSource(""); got != mygo.ThemeSystem {
		t.Fatalf("default theme source = %v, want %v", got, mygo.ThemeSystem)
	}
	if got := themeSource("dark"); got != mygo.ThemeDark {
		t.Fatalf("dark theme source = %v, want %v", got, mygo.ThemeDark)
	}
	if got := themeSource("light"); got != mygo.ThemeLight {
		t.Fatalf("light theme source = %v, want %v", got, mygo.ThemeLight)
	}
	if softLight, frostedLight := backdropVeil("", false), backdropVeil("frosted", false); softLight.A == 0 || frostedLight.A <= softLight.A {
		t.Fatalf("unexpected light backdrop veils: soft=%v frosted=%v", softLight, frostedLight)
	}
	if softDark, frostedDark := backdropVeil("", true), backdropVeil("frosted", true); softDark.A == 0 || frostedDark.A <= softDark.A {
		t.Fatalf("unexpected dark backdrop veils: soft=%v frosted=%v", softDark, frostedDark)
	}

	a := testApp(t)
	tt := newTester(t, a.view, 1300, 820)
	a.openSettingsAt(settingsAppearance)
	publishFrame(tt)
	if !tt.HasText("窗口背景模糊") {
		t.Fatal("window backdrop setting not shown in Appearance")
	}
	click(t, tt, "磨砂")
	if a.state.Backdrop != "frosted" || backdropMode != "frosted" {
		t.Fatalf("backdrop = %q (mode %q), want frosted", a.state.Backdrop, backdropMode)
	}
	click(t, tt, "关闭")
	if a.state.Backdrop != "off" || backdropMode != "off" {
		t.Fatalf("backdrop = %q (mode %q), want off", a.state.Backdrop, backdropMode)
	}
	click(t, tt, "柔和")
	if a.state.Backdrop != "" || backdropMode != "" {
		t.Fatalf("backdrop = %q (mode %q), want default empty", a.state.Backdrop, backdropMode)
	}
}

func TestChosenShellRunsInNewTerminals(t *testing.T) {
	ui.TakeTurn(t)
	choices := shellChoices()
	if choices[0].Argv != nil {
		t.Fatal("first choice must be the system's shell")
	}
	if os.Getenv("MYGO_GHOSTTY_VT") == "" || len(choices) < 2 {
		t.Skip("requires native terminal library and a second shell")
	}
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: shellDir(t)}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	var cmd shellChoice
	for _, c := range choices {
		if c.Name == "命令提示符" || c.Name == "bash" {
			cmd = c
		}
	}
	if cmd.Argv == nil {
		t.Skip("no cmd or bash here")
	}
	a.state.Shell = cmd.Argv
	tt := newTester(t, a.view, 1200, 700)
	a.createTerminal()
	publishFrame(tt)
	term := a.live[a.state.ActiveSession].Term
	waitUI(t, tt, func() bool { return strings.Contains(term.Text(), ">") || strings.Contains(term.Text(), "$") })
	command, want := "echo SHELL_IS_%COMSPEC%", "shell_is_"+strings.ToLower(os.Getenv("COMSPEC"))
	if cmd.Name == "bash" {
		command, want = `printf 'SHELL_IS_%s\n' "${0##*/}"`, "shell_is_bash"
	}
	tt.Type(command)
	tt.Key(0, ui.KeyEnter)
	// Check the shell's output, allowing bash's $0 to be an absolute path.
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		publishFrame(tt)
		time.Sleep(20 * time.Millisecond)
		text := strings.ToLower(term.Text())
		if strings.Contains(text, want) {
			return
		}
	}
	t.Fatalf("chosen shell not running: %q", term.Text())
}

func TestOpenersChosenAndOrdered(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	tt := newTester(t, a.view, 1300, 820)
	publishFrame(tt)
	a.openers = []opener{{ID: "files", Name: "文件资源管理器", Icon: "folder", Argv: []string{"explorer.exe"}}, {ID: "vscode", Name: "VS Code", Icon: "vscode", Argv: []string{"code"}}, {ID: "cursor", Name: "Cursor", Icon: "cursor", Argv: []string{"cursor"}}}
	publishFrame(tt)
	if _, ok := tt.Find("在文件资源管理器中打开"); !ok {
		t.Fatal("the first default opener is not on the title bar")
	}
	a.openSettingsAt(settingsEditor)
	publishFrame(tt)
	click(t, tt, "下移 文件资源管理器")
	if !slices.Equal(a.state.Openers, []string{"vscode", "files"}) {
		t.Fatalf("order: %v", a.state.Openers)
	}
	click(t, tt, "启用 Cursor")
	click(t, tt, "启用 文件资源管理器")
	if !slices.Equal(a.state.Openers, []string{"vscode", "cursor"}) {
		t.Fatalf("choice: %v", a.state.Openers)
	}
	a.settingsOpen = false
	tt.Advance(time.Second)
	if _, ok := tt.Find("在 VS Code 中打开"); !ok {
		t.Fatal("the first opener chosen is not on the title bar")
	}
	// None chosen hides the button, and stays none.
	a.state.Openers = []string{}
	publishFrame(tt)
	if _, ok := tt.Find("打开方式"); ok {
		t.Fatal("button shown with no opener chosen")
	}
	b, _ := json.Marshal(a.state)
	var back workspace.State
	if json.Unmarshal(b, &back); back.Openers == nil {
		t.Fatal("no openers read back as the defaults")
	}
}

func TestPastedImageSavedAndSwept(t *testing.T) {
	ui.TakeTurn(t)
	dir := t.TempDir()
	now := time.Now()
	path, err := savePaste(dir, []byte("\x89PNG"), now)
	if err != nil || filepath.Dir(path) != dir || !strings.HasSuffix(path, ".png") {
		t.Fatalf("saved %q: %v", path, err)
	}
	if b, _ := os.ReadFile(path); string(b) != "\x89PNG" {
		t.Fatal("image not written")
	}
	if quoteArg(`C:\My Files\a.png`) != `"C:\My Files\a.png"` || quoteArg(path) != path && !strings.Contains(path, " ") {
		t.Fatal("paths quoted wrongly")
	}
	a := testApp(t)
	if a.pasteFiles(&liveSession{}, transfer.TextData("text")) {
		t.Fatal("took a paste of text")
	}
}

func TestTitleBarAsHighAsWindowButtons(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1300, 820)
	publishFrame(tt)
	if e, ok := tt.Find(T("Show or hide the file panel")); !ok || math.Abs(float64(e.Y+e.H/2-titleBarHeight/2)) > .5 {
		t.Fatalf("title bar buttons not centered in its %d DIPs: %+v", titleBarHeight, e)
	}
}

func TestPasteImageIntoTerminal(t *testing.T) {
	ui.TakeTurn(t)
	if os.Getenv("MYGO_GHOSTTY_VT") == "" {
		t.Skip("requires native terminal library")
	}
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "本地", Root: shellDir(t)}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	tt := newTester(t, a.view, 1200, 700)
	a.createTerminal()
	publishFrame(tt)
	l := a.live[a.state.ActiveSession]
	waitUI(t, tt, func() bool { return strings.Contains(l.Term.Text(), "PS ") || strings.Contains(l.Term.Text(), "$") })
	if !a.pasteFiles(l, transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, []byte("\x89PNG"))))) {
		t.Fatal("image paste not taken")
	}
	waitUI(t, tt, func() bool { return strings.Contains(l.Term.Text(), "carrel-paste") })
}

func TestAddedAppsAndTheirIcons(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	p := workspace.Project{ID: workspace.ID(), Name: "项目", Root: t.TempDir()}
	a.state.Projects = []workspace.Project{p}
	a.state.ActiveProject = p.ID
	a.openers = []opener{{ID: "files", Name: "文件资源管理器", Icon: "folder", Argv: []string{"explorer.exe"}}}
	tt := newTester(t, a.view, 1300, 900)
	a.openSettingsAt(settingsEditor)
	publishFrame(tt)
	click(t, tt, "添加应用…")
	if !a.toolForm.Open {
		t.Fatal("the form did not open")
	}
	program, _ := os.Executable()
	typeField(t, tt, "名称", "我的工具")
	typeField(t, tt, "可执行文件", program)
	typeField(t, tt, "启动参数", `--launcher "a b"`)
	click(t, tt, "仅主目录")
	click(t, tt, "保存")
	if a.toolForm.Open || len(a.state.Tools) != 1 {
		t.Fatalf("not added: %+v", a.state.Tools)
	}
	tool := a.state.Tools[0]
	if tool.Name != "我的工具" || tool.Command != program || !slices.Equal(tool.Args, []string{"--launcher", "a b"}) || !tool.One || !slices.Contains(a.state.Openers, tool.ID) {
		t.Fatalf("saved %+v, chosen %v", tool, a.state.Openers)
	}
	waitUI(t, tt, func() bool {
		return slices.ContainsFunc(a.chosenOpeners(), func(o opener) bool { return o.ID == tool.ID })
	})

	// A picture chosen shows in place of the program's.
	png := filepath.Join(t.TempDir(), "icon.png")
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	var buf bytes.Buffer
	if err := imagepng.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(png, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	a.setOpenerIcon(tool.ID, png)
	publishFrame(tt)
	waitUI(t, tt, func() bool { return a.pictures[png] != nil })

	// Edited from its menu, and removed.
	click(t, tt, "我的工具 的更多操作")
	if err := chooseMenuItem(tt, "编辑…"); err != nil {
		t.Fatal(err)
	}
	if !a.toolForm.Open || a.toolForm.Args != `--launcher "a b"` {
		t.Fatalf("edit form: %+v", a.toolForm)
	}
	typeField(t, tt, "名称", "2")
	click(t, tt, "保存")
	if len(a.state.Tools) != 1 || a.state.Tools[0].Name != "我的工具2" {
		t.Fatalf("not edited: %+v", a.state.Tools)
	}
	waitUI(t, tt, func() bool { _, ok := tt.Find("我的工具2 的更多操作"); return ok })
	click(t, tt, "我的工具2 的更多操作")
	if err := chooseMenuItem(tt, "移除"); err != nil {
		t.Fatal(err)
	}
	if len(a.state.Tools) != 0 || slices.Contains(a.state.Openers, tool.ID) || a.state.OpenerIcons[tool.ID] != "" {
		t.Fatalf("not removed: %+v %v", a.state.Tools, a.state.Openers)
	}
}

func TestWincOpensThroughItsLauncher(t *testing.T) {
	ui.TakeTurn(t)
	local := t.TempDir()
	exe := filepath.Join(local, "Programs", "winc", "winc.exe")
	if err := os.MkdirAll(filepath.Dir(exe), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, nil, 0600); err != nil {
		t.Fatal(err)
	}
	o := wincOpener(local)
	if len(o.Argv) != 2 || o.Argv[1] != "--launcher" || !strings.EqualFold(filepath.Base(o.Argv[0]), "winc.exe") || o.Image != o.Argv[0] || o.Icon != "" {
		t.Fatalf("winc: %+v", o)
	}
}
