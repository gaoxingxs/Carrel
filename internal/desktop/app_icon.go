package desktop

import (
	_ "embed"
	"runtime"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

//go:embed icons/app_macos_light.png
var appMacOSLightPNG []byte

//go:embed icons/app_macos_dark.png
var appMacOSDarkPNG []byte

//go:embed icons/app_window_light.png
var appWindowLightPNG []byte

//go:embed icons/app_window_dark.png
var appWindowDarkPNG []byte

//go:embed icons/app_titlebar_light.png
var appTitlebarLightPNG []byte

//go:embed icons/app_titlebar_dark.png
var appTitlebarDarkPNG []byte

var (
	carrelMarkOnce  sync.Once
	carrelMarkLight ui.ImageSource
	carrelMarkDark  ui.ImageSource
)

func loadCarrelMarks() {
	carrelMarkOnce.Do(func() {
		if img, err := ui.DecodeImage(appTitlebarLightPNG); err == nil {
			carrelMarkLight = img
		}
		if img, err := ui.DecodeImage(appTitlebarDarkPNG); err == nil {
			carrelMarkDark = img
		}
	})
}

// carrelMarkImage returns the light or dark app icon for the current UI theme.
func carrelMarkImage() ui.ImageSource {
	loadCarrelMarks()
	if dark && carrelMarkDark != nil {
		return carrelMarkDark
	}
	if carrelMarkLight != nil {
		return carrelMarkLight
	}
	return carrelMark
}

func appIconPayload(goos string, isDark bool) []byte {
	if goos == "darwin" {
		if isDark {
			return appMacOSDarkPNG
		}
		return appMacOSLightPNG
	}
	if isDark {
		return appWindowDarkPNG
	}
	return appWindowLightPNG
}

// syncAppIcon updates the OS-level application icon when the active light/dark
// appearance changes: Dock icon on macOS, window/taskbar icon on Windows/Linux.
func (a *App) syncAppIcon(isDark bool) {
	if a.iconSynced && a.iconDark == isDark {
		return
	}
	if a.win == nil && a.iconApply == nil {
		return
	}
	a.iconSynced = true
	a.iconDark = isDark
	payload := appIconPayload(runtime.GOOS, isDark)
	if a.iconApply != nil {
		a.iconApply(isDark, payload)
		return
	}
	if runtime.GOOS == "darwin" {
		_ = mygo.App.Dock.SetIcon(payload)
		return
	}
	_ = a.win.SetIcon(payload)
}
