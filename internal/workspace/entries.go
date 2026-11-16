package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"carrel/internal/i18n"
)

// Files and folders made, renamed and moved away in a project's folders,
// confined to them as reads are (Resolve).

// checkName rejects a name no file can have, or that leaves its folder.
// With nested, a name may make folders on its way, as "src/app.go".
func checkName(name string, nested bool) (string, error) {
	name = strings.TrimSpace(name)
	clean := filepath.Clean(filepath.FromSlash(name))
	if name == "" || clean == "." {
		return "", errors.New(i18n.T("Enter a name"))
	}
	if filepath.IsAbs(clean) || filepath.VolumeName(clean) != "" {
		return "", errors.New(i18n.T("A relative path is needed"))
	}
	parts := strings.Split(clean, string(filepath.Separator))
	if !nested && len(parts) > 1 {
		return "", errors.New(i18n.T("A name can't hold a slash"))
	}
	for _, part := range parts {
		if part == ".." {
			return "", errors.New(i18n.T("The path leads outside the project"))
		}
		bad := "/"
		if runtime.GOOS == "windows" {
			bad = `<>:"/\|?*`
		}
		if strings.ContainsAny(part, bad) || strings.TrimRight(part, ". ") != part && runtime.GOOS == "windows" {
			return "", errors.New(i18n.Tf("%s isn't a name a file can have", part))
		}
	}
	return clean, nil
}

// placeIn is where name goes in the folder dir of root: its full path and
// the path relative to root.
func placeIn(p Project, root, dir, name string, nested bool) (full, rel string, err error) {
	clean, err := checkName(name, nested)
	if err != nil {
		return "", "", err
	}
	parent, err := Resolve(p, root, dir)
	if err != nil {
		return "", "", err
	}
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return "", "", errors.New(i18n.T("The folder is gone"))
	}
	return filepath.Join(parent, clean), filepath.Join(dir, clean), nil
}

// existsError is the error for a name taken.
func existsError(name string) error {
	return errors.New(i18n.Tf("%s already exists", filepath.Base(name)))
}

// CreateFile makes an empty file name in the folder dir of root, making
// the folders on its way, and returns its path relative to root.
func CreateFile(p Project, root, dir, name string) (string, error) {
	full, rel, err := placeIn(p, root, dir, name, true)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		return "", err
	}
	f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if errors.Is(err, fs.ErrExist) {
		return "", existsError(full)
	}
	if err != nil {
		return "", err
	}
	return rel, f.Close()
}

// CreateFolder makes the folder name in the folder dir of root, and those
// on its way, and returns its path relative to root.
func CreateFolder(p Project, root, dir, name string) (string, error) {
	full, rel, err := placeIn(p, root, dir, name, true)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(full); err == nil {
		return "", existsError(full)
	}
	return rel, os.MkdirAll(full, 0755)
}

// Rename gives the file or folder at rel in root the name name, in the
// same folder, and returns its new path relative to root. A change of case
// alone renames it too, on file systems that ignore case.
func Rename(p Project, root, rel, name string) (string, error) {
	if rel == "" || rel == "." {
		return "", errors.New(i18n.T("A project's folder is renamed outside Carrel"))
	}
	from, err := Locate(p, root, rel)
	if err != nil {
		return "", err
	}
	to, newRel, err := placeIn(p, root, parentOf(rel), name, false)
	if err != nil {
		return "", err
	}
	if filepath.Base(from) == filepath.Base(to) {
		return rel, nil
	}
	if _, err := os.Lstat(to); err == nil && !strings.EqualFold(from, to) {
		return "", existsError(to)
	}
	return newRel, os.Rename(from, to)
}

// Locate is the full path of the file or folder at rel in root, a link
// itself rather than what it leads to, which must be in one of the
// project's folders, not such a folder itself.
func Locate(p Project, root, rel string) (string, error) {
	if rel == "" || rel == "." {
		return "", errors.New(i18n.T("A project's folder is removed outside Carrel"))
	}
	full, _, err := placeIn(p, root, parentOf(rel), filepath.Base(rel), false)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(full); err != nil {
		return "", err
	}
	return full, nil
}

// parentOf is the folder of rel, "" for the top of its root.
func parentOf(rel string) string {
	dir := filepath.Dir(rel)
	if dir == "." {
		return ""
	}
	return dir
}
