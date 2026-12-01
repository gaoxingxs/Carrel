package i18n

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Every text the code translates by a literal has Chinese words, as have
// those it translates through a variable.
func TestChineseCoversTheInterface(t *testing.T) {
	call := regexp.MustCompile(`\b(?:i18n\.)?Tf?\(("(?:[^"\\]|\\.)*")`)
	missing := map[string]string{}
	err := filepath.WalkDir("..", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || filepath.Base(filepath.Dir(path)) == "i18n" {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range call.FindAllSubmatch(b, -1) {
			s, err := strconv.Unquote(string(m[1]))
			if err != nil {
				t.Fatalf("%s: %s", path, m[1])
			}
			if _, ok := zh[s]; !ok {
				missing[s] = path
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Translated through variables: panels, scopes, agents, apps and tasks.
	for _, s := range []string{"Files", "Changes", "Graph", "Working tree", "This session", "Custom", "Terminal", "File Explorer", "Finder", "File Manager",
		"About", "GitHub", "Release notes", "Report an issue",
		"Installing herdr-core…", "Updating herdr-core…", "Restarting the herdr-core server…", "Install failed", "Update failed", "Restart failed", "Needs you", "Working", "Idle"} {
		if _, ok := zh[s]; !ok {
			missing[s] = "(variable)"
		}
	}
	for s, path := range missing {
		t.Errorf("no Chinese for %q (%s)", s, path)
	}
}

func TestSetAndFallBack(t *testing.T) {
	defer Set("")
	Set("zh")
	if Lang() != "zh" || T("Cancel") != "取消" || Tf("Terminal %d", 2) != "终端 2" {
		t.Fatalf("Chinese: %q %q", T("Cancel"), Tf("Terminal %d", 2))
	}
	if T("no such text") != "no such text" {
		t.Fatal("text missing from a catalog should show as written")
	}
	Set("xx")
	if Lang() != "en" || T("Cancel") != "Cancel" {
		t.Fatal("an unknown language should be English")
	}
}
