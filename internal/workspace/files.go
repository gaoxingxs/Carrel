package workspace

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"unicode/utf8"
)

type Entry struct {
	Name, Path string
	Dir, Link  bool
}

func ListFiles(p Project, root, relative string) ([]Entry, error) {
	full, err := Resolve(p, root, relative)
	if err != nil {
		return nil, err
	}
	items, err := os.ReadDir(full)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, 0, len(items))
	for _, e := range items {
		if e.Name() == ".git" {
			continue
		}
		entries = append(entries, Entry{Name: e.Name(), Path: filepath.Join(relative, e.Name()), Dir: e.IsDir(), Link: e.Type()&os.ModeSymlink != 0})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Dir != entries[j].Dir {
			return entries[i].Dir
		}
		return entries[i].Name < entries[j].Name
	})
	return entries, nil
}

func ReadText(p Project, root, relative string) (string, error) {
	full, err := Resolve(p, root, relative)
	if err != nil {
		return "", err
	}
	f, err := os.Open(full)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("仅预览普通文件")
	}
	b, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil {
		return "", err
	}
	if len(b) > 1<<20 {
		return "", errors.New("文件超过 1 MB，请在外部编辑器打开")
	}
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return "", errors.New("二进制或非 UTF-8 文件，请在外部编辑器打开")
	}
	return string(b), nil
}
