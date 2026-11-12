// Package i18n translates the interface. Its text is written in English,
// which is also the default; a catalog gives each language its words for
// that text. Text missing from a catalog shows in English.
package i18n

import (
	"fmt"
	"sync/atomic"
)

// Language is a language the interface speaks, named in itself.
type Language struct{ Code, Name string }

// Languages are those offered, English first.
var Languages = []Language{{"en", "English"}, {"zh", "简体中文"}}

var catalogs = map[string]map[string]string{"zh": zh}

type language struct {
	code    string
	catalog map[string]string
}

// current is the language in use; nil is English. Errors are worded off
// the UI thread too.
var current atomic.Pointer[language]

// Set picks the language by its code; an unknown one is English.
func Set(code string) {
	if c, ok := catalogs[code]; ok {
		current.Store(&language{code, c})
		return
	}
	current.Store(nil)
}

// Lang is the code of the language in use.
func Lang() string {
	if l := current.Load(); l != nil {
		return l.code
	}
	return "en"
}

// T is s in the language in use.
func T(s string) string {
	if l := current.Load(); l != nil {
		if t, ok := l.catalog[s]; ok {
			return t
		}
	}
	return s
}

// Tf formats the translation of format.
func Tf(format string, args ...any) string { return fmt.Sprintf(T(format), args...) }
