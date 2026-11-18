package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/transfer"
)

// Agent CLIs take an image from a terminal as a path to its file: a paste
// of the clipboard's image alone is saved as a PNG and its path pasted, and
// a paste of files copied in the file manager pastes their paths.

// pasteDir holds the images pasted, for a week.
func pasteDir() string { return filepath.Join(os.TempDir(), "carrel-paste") }

// pasteFiles takes a paste without text: it reports whether it did.
func (a *App) pasteFiles(live *liveSession, d transfer.Data) bool {
	if text, err := d.Read(transfer.Text); err == nil && len(text) > 0 {
		return false
	}
	if files, err := d.Files(); err == nil && len(files) > 0 {
		for i, f := range files {
			files[i] = quoteArg(f)
		}
		live.Term.Paste(strings.Join(files, " ") + " ")
		return true
	}
	png, err := d.Read(transfer.PNG)
	if err != nil || len(png) == 0 {
		return false
	}
	term := live.Term
	go func() {
		path, err := savePaste(pasteDir(), png, time.Now())
		a.post(func() {
			if err != nil {
				a.notify(Tf("Couldn't paste the image: %s", err.Error()))
				return
			}
			term.Paste(quoteArg(path) + " ")
		})
	}()
	return true
}

// savePaste writes a pasted image under dir, named for when it came.
func savePaste(dir string, png []byte, now time.Time) (string, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, fmt.Sprintf("paste-%s-*.png", now.Format("20060102-150405")))
	if err != nil {
		return "", err
	}
	_, err = f.Write(png)
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	return f.Name(), err
}

// sweepPastes removes images pasted over a week before now.
func sweepPastes(now time.Time) {
	entries, err := os.ReadDir(pasteDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > 7*24*time.Hour {
			_ = os.Remove(filepath.Join(pasteDir(), e.Name()))
		}
	}
}

// quoteArg quotes a path with spaces, as a shell or an agent reads it.
func quoteArg(s string) string {
	if strings.ContainsAny(s, " \t") {
		return `"` + s + `"`
	}
	return s
}
