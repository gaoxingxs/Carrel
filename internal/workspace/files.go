package workspace

import (
	"agentdesk/internal/i18n"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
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

// maxEdit is the largest file opened to edit.
const maxEdit = 8 << 20

// File is a text file as read to edit, and how the file was then, to tell
// whether something else wrote it since.
type File struct {
	Path     string
	Text     string
	Modified time.Time
	Size     int64
	Missing  bool // it does not exist, as a file deleted
}

// Same reports whether two reads found the file unchanged.
func (f File) Same(g File) bool {
	return f.Missing == g.Missing && f.Size == g.Size && f.Modified.Equal(g.Modified)
}

// Stat is how a file is now, without its text.
func Stat(path string) (File, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return File{Path: path, Missing: true}, nil
	}
	if err != nil {
		return File{}, err
	}
	if !info.Mode().IsRegular() {
		return File{}, errors.New(i18n.T("Only regular files open here"))
	}
	return File{Path: path, Modified: info.ModTime(), Size: info.Size()}, nil
}

// ReadFile reads a text file to edit; one that does not exist reads empty.
func ReadFile(path string) (File, error) {
	f, err := Stat(path)
	if err != nil || f.Missing {
		return f, err
	}
	if f.Size > maxEdit {
		return File{}, errors.New(i18n.T("The file is over 8 MB; open it in another editor"))
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return File{}, err
	}
	if err = textOnly(b); err != nil {
		return File{}, err
	}
	f.Text = string(b)
	return f, nil
}

func textOnly(b []byte) error {
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return errors.New(i18n.T("A binary or non-UTF-8 file; open it in another editor"))
	}
	return nil
}

// TextOnly rejects what an editor cannot show, as text from Git.
func TextOnly(s string) error { return textOnly([]byte(s)) }

// ErrChanged is a save refused because something else wrote the file since
// it was read.
var ErrChanged = errors.New("The file was changed by another program")

// WriteFile writes text over a file read as since, keeping its mode; it
// refuses with ErrChanged when the file changed since, unless forced.
func WriteFile(path string, text io.WriterTo, since File, force bool) (File, error) {
	now, err := Stat(path)
	if err != nil {
		return File{}, err
	}
	if !force && !now.Same(since) {
		return now, ErrChanged
	}
	mode := os.FileMode(0644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return File{}, err
	}
	_, err = text.WriteTo(f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return File{}, err
	}
	return Stat(path)
}
