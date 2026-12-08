package desktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSettingsSearchFindsAcrossSections(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1300, 820)
	tt.Key(ui.Cmd, ui.KeyComma)
	if !tt.HasText("语言") || tt.HasText("自动换行") {
		t.Fatal("settings did not open on General")
	}
	// The name shown, in another section.
	typeField(t, tt, "搜索设置", "换行")
	publishFrame(tt)
	if !tt.HasText("自动换行") || tt.HasText("语言") {
		t.Fatalf("search for 换行: %v", tt.Texts())
	}
	// A word it answers to in English, and its section named above it.
	a.settings.query = "dark"
	publishFrame(tt)
	if !tt.HasText("主题") || !tt.HasText("外观") || tt.HasText("自动换行") {
		t.Fatal("search for dark did not find the theme")
	}
	// Words of the section's name find its settings.
	a.settings.query = "agent codex"
	publishFrame(tt)
	if _, ok := tt.AccessByRole(ui.RoleTextField, "Codex 启动命令"); !ok {
		t.Fatal("search for agent codex did not find Codex's command")
	}
	if _, ok := tt.AccessByRole(ui.RoleTextField, "Claude Code 启动命令"); ok {
		t.Fatal("search for codex found Claude Code's command")
	}
	a.settings.query = "zzzz"
	publishFrame(tt)
	if !tt.HasText("没有匹配的设置") {
		t.Fatal("no word for nothing found")
	}
	// A section chosen ends the search.
	click(t, tt, "终端")
	if a.settings.query != "" || a.settingsSection != settingsTerminal || !tt.HasText("终端后端") {
		t.Fatalf("section not shown after search: %q %v", a.settings.query, a.settingsSection)
	}
}

func TestKeyboardShortcutsListed(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1300, 820)
	publishFrame(tt)
	keys, ok := tt.Find(T("Keyboard shortcuts") + " · " + shortcut("/"))
	usage, ok2 := tt.Find(T("Usage"))
	if !ok || !ok2 || keys.X >= usage.X || keys.Y != usage.Y {
		t.Fatalf("the shortcuts button is not just left of usage: %+v %+v", keys, usage)
	}
	click(t, tt, T("Keyboard shortcuts")+" · "+shortcut("/"))
	tt.Advance(time.Second)
	if !a.keysOpen || !tt.HasText("关闭标签页") || !tt.HasText("切换到第 1–9 个标签页") {
		t.Fatal("shortcuts not listed")
	}
	click(t, tt, "完成")
	tt.Advance(time.Second)
	if a.keysOpen {
		t.Fatal("list did not close")
	}
	tt.Key(appMod, ui.KeySlash)
	if !a.keysOpen {
		t.Fatal("its shortcut did not open the list")
	}
	// Every shortcut the app takes is listed with a name and keys.
	for _, k := range a.keyBindings() {
		if k.name == "" || k.group == "" || len(keyCaps(k.mods, k.keyName)) < 2 {
			t.Fatalf("shortcut listed without its keys: %+v", k)
		}
	}
}
