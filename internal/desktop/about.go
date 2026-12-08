package desktop

import (
	"context"
	"errors"
	"net/http"
	"runtime"
	"strings"

	"carrel/internal/appupdate"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type aboutState struct {
	checking bool
	checked  bool
	release  appupdate.Release
	err      error
}

var (
	checkAppUpdate = func(ctx context.Context, version string) (appupdate.Release, error) {
		return appupdate.Check(ctx, &http.Client{Transport: netproxy.Transport(), Timeout: appupdate.Timeout}, version)
	}
	openAboutLink = mygo.Shell.OpenExternal
)

func (a *App) checkForUpdates() {
	if a.about.checking {
		return
	}
	a.about = aboutState{checking: true}
	version := mygo.App.Version()
	go func() {
		release, err := checkAppUpdate(a.ctx, version)
		a.post(func() { a.about = aboutState{checked: true, release: release, err: err} })
	}()
}

func (a *App) openAboutPage(url string) {
	go func() {
		if err := openAboutLink(url); err != nil {
			a.post(func() { a.notify(T("Couldn't open the browser")) })
		}
	}()
}

func (s aboutState) status() (string, style.Color) {
	switch {
	case s.checking:
		return T("Checking for updates…"), muted
	case errors.Is(s.err, appupdate.ErrNoRelease):
		return T("No public release found"), muted
	case errors.Is(s.err, appupdate.ErrRateLimit):
		return T("GitHub request limit reached. Try again later."), yellow
	case s.err != nil:
		return T("Couldn't check for updates. Check your connection and try again."), red
	case !s.checked:
		return "", muted
	case !s.release.Comparable:
		return Tf("Latest release: v%s", s.release.Version), muted
	case s.release.Newer:
		return Tf("New version available: v%s", s.release.Version), green
	default:
		return T("You're up to date"), green
	}
}

func (a *App) aboutSettings() {
	modelShow(
		func() bool {
			return a.settingShown(T("Version"))
		}, func() {
			ui.Row().Key("about-app").Style(style.Gap(16), style.Padding(8, 0, 24, 0)).Children(func() {
				ui.Image(func() ui.ImageSource {
					currentModel().appearance.Get()
					return carrelMarkImage()
				}).Style(style.Width(52), style.Height(52), style.NoShrink(true))
				ui.Column().Style(style.Gap(4)).Children(func() {
					ui.Text("Carrel").Style(themeStyle(func() style.Attr {
						return style.FontSize(textDisplay)
					}), style.FontWeight(700))
					version := T("Development build")
					if v := mygo.App.Version(); v != "" {
						version = "v" + strings.TrimPrefix(v, "v")
					}
					platform := map[string]string{"windows": "Windows", "darwin": "macOS", "linux": "Linux"}[runtime.GOOS]
					ui.Text(version+" · "+platform+" / "+runtime.GOARCH).Style(themeStyle(func() style.Attr {
						return style.FontSize(textSmall)
					}), themeStyle(func() style.Attr {
						return style.TextColor(muted)
					}))
				})
			})
		})
	modelShow(
		func() bool {
			return a.settingShown(T("Check for updates"))
		}, func() {
			modelSection(func() aboutState { return a.about }, func() {
				ui.Column().Key("about-update").Style(style.Width(style.Fill), style.Gap(10), style.Margin(0, 0, 24, 0)).Children(func() {
					ui.Row().Style(style.Gap(10)).Children(func() {
						button("check-update", T("Check for updates")).Disabled(modelValue(func() bool {
							return a.about.checking
						})).OnClick(modelAction(a.checkForUpdates))
						if a.about.checking {
							spinner(14)
						} else if a.about.err == nil && a.about.checked && (a.about.release.Newer || !a.about.release.Comparable) {
							primaryButton("download-update", T("Download update")).OnClick(modelAction(func() { a.openAboutPage(a.about.release.URL) }))
						}
					})
					if text, color := a.about.status(); text != "" {
						ui.Text(text).Style(themeStyle(func() style.Attr {
							return style.FontSize(textSmall)
						}), style.TextColor(color), style.Width(style.Fill))
					}
				})
			})
		})
	for _, link := range []struct{ label, path string }{
		{"GitHub", ""}, {"Release notes", "/releases"}, {"Report an issue", "/issues"},
	} {
		if !a.settingShown(T(link.label)) {
			continue
		}
		b := ui.ButtonBase().Key(link.label).Label(T(link.label)).Style(style.Height(42), style.Width(style.Fill), style.Padding(0, 10), style.Gap(12), style.Radius(radiusControl), themeStyle(func() style.Attr {
			return style.TextColor(fg)
		}))

		b.Style(themeStyle(func() style.
			Attr {
			return style.Hover(

				style.Background(fillHover))
		}))

		b.Children(func() {
			ui.Text(T(link.label)).Style(themeStyle(func() style.Attr {
				return style.FontSize(textBody)
			}), style.Grow(1))
			icon("external").Style(style.Width(14), style.Height(14), themeStyle(func() style.Attr {
				return style.TextColor(muted)
			}))
		}).OnClick(modelAction(func() { a.openAboutPage(appupdate.RepositoryURL + link.path) }))
	}
}
