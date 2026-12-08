package desktop

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"carrel/internal/appupdate"
	"carrel/internal/i18n"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestAboutChecksOnDemandAndOpensLinks(t *testing.T) {
	ui.TakeTurn(t)
	oldCheck, oldOpen, oldVersion := checkAppUpdate, openAboutLink, mygo.App.Version()
	t.Cleanup(func() { checkAppUpdate, openAboutLink = oldCheck, oldOpen; mygo.App.SetVersion(oldVersion) })
	mygo.App.SetVersion("0.5.0")
	var requests atomic.Int32
	replies := make(chan error, 2)
	checkAppUpdate = func(ctx context.Context, version string) (appupdate.Release, error) {
		requests.Add(1)
		if version != "0.5.0" {
			t.Errorf("wrong installed version: %s", version)
		}
		select {
		case err := <-replies:
			return appupdate.Release{Version: "0.6.0", URL: appupdate.RepositoryURL + "/releases/tag/v0.6.0", Newer: true, Comparable: true}, err
		case <-ctx.Done():
			return appupdate.Release{}, ctx.Err()
		}
	}
	opened := make(chan string, 4)
	openAboutLink = func(url string) error { opened <- url; return nil }
	a := testApp(t)
	tt := newTester(t, a.view, 1200, 800)
	a.openSettings()
	publishFrame(tt)
	click(t, tt, T("About"))
	tt.Advance(time.Second)
	if !tt.HasText("v0.5.0") || requests.Load() != 0 || tt.FrameRequested() {
		t.Fatal("opening About should show the version and remain idle")
	}
	saveShot(t, tt, "about-idle.png")
	click(t, tt, T("Check for updates"))
	if b, ok := tt.AccessByRole(ui.RoleButton, T("Check for updates")); !ok || !b.Disabled || !tt.HasText(T("Checking for updates…")) {
		t.Fatal("checking state missing")
	}
	a.checkForUpdates() // Repeated clicks must not start parallel requests.
	click(t, tt, T("General"))
	if a.settingsSection != settingsGeneral {
		t.Fatal("pending request blocked navigation")
	}
	replies <- errors.New("offline")
	waitUI(t, tt, func() bool { return a.about.checked })
	click(t, tt, T("About"))
	if !tt.HasText(T("Couldn't check for updates. Check your connection and try again.")) || requests.Load() != 1 {
		t.Fatal("failure or request deduplication missing")
	}
	click(t, tt, T("Check for updates"))
	replies <- nil
	waitUI(t, tt, func() bool { return a.about.checked })
	if !tt.HasText(Tf("New version available: v%s", "0.6.0")) || requests.Load() != 2 {
		t.Fatal("retry did not show the new version")
	}
	tt.Advance(time.Second)
	saveShot(t, tt, "about-update.png")
	for _, link := range []struct{ label, path string }{
		{"Download update", "/releases/tag/v0.6.0"}, {"GitHub", ""}, {"Release notes", "/releases"}, {"Report an issue", "/issues"},
	} {
		click(t, tt, T(link.label))
		select {
		case url := <-opened:
			if url != appupdate.RepositoryURL+link.path {
				t.Fatal("wrong link", url)
			}
		case <-time.After(time.Second):
			t.Fatal("link did not open", link.label)
		}
	}
	click(t, tt, T("Done"))
	a.openSettingsAt(settingsAbout)
	publishFrame(tt)
	if !tt.HasText(Tf("New version available: v%s", "0.6.0")) || requests.Load() != 2 {
		t.Fatal("reopening lost the result or repeated the request")
	}
}

func TestAboutSearchAndLanguages(t *testing.T) {
	ui.TakeTurn(t)
	t.Cleanup(func() { i18n.Set("zh") })
	a := testApp(t)
	tt := newTester(t, a.view, 1000, 700)
	for _, lang := range []string{"zh", "en"} {
		i18n.Set(lang)
		a.openSettingsAt(settingsAbout)
		a.about = aboutState{checked: true, release: appupdate.Release{Version: "0.5.0", Comparable: true}}
		publishFrame(tt)
		for _, label := range []string{"Check for updates", "GitHub", "Release notes", "Report an issue", "You're up to date"} {
			if !tt.HasText(T(label)) {
				t.Fatal("missing About content", lang, label)
			}
		}
		for query, want := range map[string]string{"github": "GitHub", "升级": "Check for updates", "changelog": "Release notes", "反馈": "Report an issue", "version": "Development build"} {
			a.settings.query = query
			publishFrame(tt)
			if !tt.HasText(T(want)) {
				t.Fatal("settings search missed About", query)
			}
		}
		a.settings.query = ""
		a.about = aboutState{checked: true, err: appupdate.ErrRateLimit}
		publishFrame(tt)
		if !tt.HasText(T("GitHub request limit reached. Try again later.")) {
			t.Fatal("rate limit missing")
		}
		a.about = aboutState{checked: true, release: appupdate.Release{Version: "0.6.0"}}
		publishFrame(tt)
		if !tt.HasText(Tf("Latest release: v%s", "0.6.0")) || tt.HasText(T("You're up to date")) {
			t.Fatal("unknown build version reported as up to date")
		}
	}
}
