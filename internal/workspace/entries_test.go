package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEntriesStayInTheProject(t *testing.T) {
	root := t.TempDir()
	p := Project{ID: ID(), Root: root}
	rel, err := CreateFile(p, root, "", "src/app/main.go")
	if err != nil || rel != filepath.Join("src", "app", "main.go") {
		t.Fatalf("nested file: %q %v", rel, err)
	}
	if _, err := CreateFile(p, root, "src", "app/main.go"); err == nil {
		t.Fatal("made a file over another")
	}
	if _, err := CreateFolder(p, root, "", "docs/notes"); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateFolder(p, root, "", "docs"); err == nil {
		t.Fatal("made a folder over another")
	}
	for _, bad := range []string{"", "  ", "../out.txt", "a/../../b", filepath.Join(root, "abs")} {
		if _, err := CreateFile(p, root, "", bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	rel, err = Rename(p, root, filepath.Join("src", "app", "main.go"), "app.go")
	if err != nil || rel != filepath.Join("src", "app", "app.go") {
		t.Fatalf("rename: %q %v", rel, err)
	}
	if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
		t.Fatal(err)
	}
	if _, err := Rename(p, root, rel, "sub/x.go"); err == nil {
		t.Fatal("rename moved the file")
	}
	if _, err := CreateFile(p, root, filepath.Join("src", "app"), "b.go"); err != nil {
		t.Fatal(err)
	}
	if _, err := Rename(p, root, rel, "b.go"); err == nil {
		t.Fatal("rename over another file")
	}
	if _, err := Rename(p, root, rel, "APP.go"); err != nil {
		t.Fatalf("change of case: %v", err)
	}
	if _, err := Locate(p, root, ""); err == nil {
		t.Fatal("located the project's own folder to delete")
	}
	if _, err := CreateFile(p, t.TempDir(), "", "x"); err == nil {
		t.Fatal("made a file outside the project's folders")
	}
}
