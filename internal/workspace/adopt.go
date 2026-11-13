package workspace

import (
	"os"
	"path/filepath"
	"slices"
)

// adoptedMark, in the data directory, records that the data kept under the
// app's earlier name was brought in: an earlier app started again later
// keeps its own.
const adoptedMark = ".adopted"

// Pending reports whether from holds data the app kept under an earlier
// name, not yet brought into dir.
func Pending(dir, from string) bool {
	return from != "" && from != dir && exists(filepath.Join(from, "workspace.json")) && !exists(filepath.Join(dir, adoptedMark))
}

// Adopt moves the data in from into dir when Pending, over what dir has: at
// most what a launch made while the earlier app still ran. workspace.json
// moves last, so an adoption cut short is taken up at the next launch.
func Adopt(dir, from string) (bool, error) {
	if !Pending(dir, from) {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return false, err
	}
	if err := moveInto(from, dir); err != nil {
		return false, err
	}
	return true, os.WriteFile(filepath.Join(dir, adoptedMark), nil, 0600)
}

func moveInto(src, dst string) error {
	info, err := os.Stat(dst)
	if err != nil || !info.IsDir() {
		return os.Rename(src, dst)
	}
	items, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if i := slices.IndexFunc(items, func(e os.DirEntry) bool { return e.Name() == "workspace.json" }); i >= 0 {
		ws := items[i]
		items = append(slices.Delete(items, i, i+1), ws)
	}
	for _, item := range items {
		if err := moveInto(filepath.Join(src, item.Name()), filepath.Join(dst, item.Name())); err != nil {
			return err
		}
	}
	return os.Remove(src)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
