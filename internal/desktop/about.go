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

func (s aboutState) status() (string, ui.Color) {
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

func (a *App) aboutSettings(c *ui.Context) {
	if a.settingShown(T("Version")) {
		ui.Row(c.Key("about-app")).Gap(16).Padding(8, 0, 24, 0).Children(func() {
			ui.Image(c, carrelMarkImage()).Size(52, 52).Shrink(0)
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, "Carrel").FontSize(textDisplay).FontWeight(700)
				version := T("Development build")
				if v := mygo.App.Version(); v != "" {
					version = "v" + strings.TrimPrefix(v, "v")
				}
				platform := map[string]string{"windows": "Windows", "darwin": "macOS", "linux": "Linux"}[runtime.GOOS]
				ui.Text(c, version+" · "+platform+" / "+runtime.GOARCH).FontSize(textSmall).TextColor(muted)
			})
		})
	}
	if a.settingShown(T("Check for updates")) {
		ui.Column(c.Key("about-update")).FillWidth().Gap(10).Margin(0, 0, 24, 0).Children(func() {
			ui.Row(c).Gap(10).Children(func() {
				button(c, "check-update", T("Check for updates")).Disabled(a.about.checking).OnClick(a.checkForUpdates)
				if a.about.checking {
					spinner(c, 14)
				} else if a.about.err == nil && a.about.checked && (a.about.release.Newer || !a.about.release.Comparable) {
					primaryButton(c, "download-update", T("Download update")).OnClick(func() { a.openAboutPage(a.about.release.URL) })
				}
			})
			if text, color := a.about.status(); text != "" {
				ui.Text(c, text).FontSize(textSmall).TextColor(color).FillWidth().Wrap()
			}
		})
	}
	for _, link := range []struct{ label, path string }{
		{"GitHub", ""}, {"Release notes", "/releases"}, {"Report an issue", "/issues"},
	} {
		if !a.settingShown(T(link.label)) {
			continue
		}
		b := ui.ButtonBase(c.Key(link.label)).Label(T(link.label)).Height(42).FillWidth().Padding(0, 10).Gap(12).Radius(radiusControl).TextColor(fg)
		if b.Hovered() {
			b.Background(fillHover)
		}
		b.Children(func() {
			ui.Text(c, T(link.label)).FontSize(textBody).Grow(1)
			icon(c, "external").Size(14, 14).TextColor(muted)
		}).OnClick(func() { a.openAboutPage(appupdate.RepositoryURL + link.path) })
	}
}
