package desktop

import (
	"os"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A stand-in installer that prints and exits with code; never the real one.
func fakeInstaller(text string, code int) []string {
	if runtime.GOOS == "windows" {
		return []string{"cmd.exe", "/d", "/c", "echo " + text + "&& exit /b " + map[int]string{0: "0", 1: "1"}[code]}
	}
	return []string{"/bin/sh", "-c", "echo " + text + "; exit " + map[int]string{0: "0", 1: "1"}[code]}
}

func TestFirstRunSetup(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	a.agentsFound = map[string]bool{"Claude Code": true, "Codex": false, "Gemini CLI": false, "OpenCode": false}
	tt := newTester(t, a.view, 1300, 820)
	for _, want := range []string{"让每个 Agent，各就其位。", "本地终端", "安装 herdr-core"} {
		if !tt.HasText(want) {
			t.Fatalf("first screen lacks %q", want)
		}
	}
	click(t, tt, "添加第一个项目")
	if !a.projectForm.Open {
		t.Fatal("add project did not open")
	}
}

func TestCoreInstallFailureThenSuccess(t *testing.T) {
	ui.TakeTurn(t)
	a := testApp(t)
	tt := newTester(t, a.view, 1300, 820)
	a.installerArgv = fakeInstaller("INSTALL_BOOM", 1)
	click(t, tt, "安装 herdr-core")
	// The fixture can finish before the click's final frame is painted.
	if !a.install.Running && a.install.Output == "" {
		t.Fatal("install did not start")
	}
	waitUI(t, tt, func() bool { return !a.install.Running })
	if !a.install.Failed || !tt.HasText("安装失败") {
		t.Fatalf("failure not shown: %+v", a.install)
	}
	click(t, tt, "查看输出")
	if a.preview == nil || len(a.preview.Lines) == 0 || a.preview.Lines[0] != "INSTALL_BOOM" {
		t.Fatalf("installer output not shown: %+v", a.preview)
	}
	click(t, tt, "返回终端")

	if findHC() == "" || os.Getenv("CARREL_TEST_HC") != "1" {
		t.Skip("success connects to an installed herdr-core: set CARREL_TEST_HC=1")
	}
	a.installerArgv = fakeInstaller("INSTALLED", 0)
	click(t, tt, "重试")
	waitUI(t, tt, func() bool { return a.core != nil })
	publishFrame(tt)
	if a.coreVersion == "" || tt.HasText("安装 herdr-core") {
		t.Fatal("connected core still offers installation")
	}
}
