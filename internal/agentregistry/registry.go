// Package agentregistry assembles immutable built-in adapters. Lookup has no
// filesystem access, timers or process probes; runtime availability is checked
// by the caller using its current session and permissions.
package agentregistry

import (
	"fmt"
	"iter"
	"slices"
	"strings"

	"carrel/internal/agentadapters/antigravity"
	"carrel/internal/agentadapters/claude"
	"carrel/internal/agentadapters/codebuddy"
	"carrel/internal/agentadapters/codex"
	"carrel/internal/agentadapters/gemini"
	"carrel/internal/agentadapters/opencode"
	"carrel/internal/agentadapters/pi"
	"carrel/internal/agentapi"
)

type Registry struct {
	ordered []*agentapi.Adapter
	byName  map[string]*agentapi.Adapter
}

// New allows a test or another composition root to supply its own adapters
// without mutating the built-ins. Duplicate IDs and legacy names are errors.
func New(adapters ...agentapi.Adapter) (*Registry, error) {
	r := &Registry{byName: map[string]*agentapi.Adapter{}}
	for _, definition := range adapters {
		a := clone(definition)
		if strings.TrimSpace(string(a.ID)) == "" || strings.TrimSpace(a.Name) == "" {
			return nil, fmt.Errorf("agent needs an ID and name")
		}
		if err := validate(a); err != nil {
			return nil, fmt.Errorf("agent %s: %w", a.ID, err)
		}
		names := append([]string{string(a.ID), a.Name}, a.Aliases...)
		for _, name := range names {
			if strings.TrimSpace(name) == "" {
				return nil, fmt.Errorf("agent %s has an empty alias", a.ID)
			}
			if old := r.byName[name]; old != nil && old != &a {
				return nil, fmt.Errorf("duplicate agent name %q", name)
			}
			r.byName[name] = &a
		}
		r.ordered = append(r.ordered, &a)
	}
	return r, nil
}

// Get returns a read-only definition. State belongs to the caller's Context,
// UsageState or index; implementations must not mutate a registered adapter.
func (r *Registry) Get(name string) *agentapi.Adapter {
	if r == nil {
		return nil
	}
	return r.byName[name]
}
func (r *Registry) All() []*agentapi.Adapter { return slices.Clone(r.ordered) }
func (r *Registry) Adapters() iter.Seq[*agentapi.Adapter] {
	return func(yield func(*agentapi.Adapter) bool) {
		for _, a := range r.ordered {
			if !yield(a) {
				return
			}
		}
	}
}

// Decode is also used by the desktop/mobile transcript service. A custom
// composition root exercises exactly the same dispatch without global writes.
func (r *Registry) Decode(name string, line []byte, state *agentapi.Context, child bool) []agentapi.Message {
	if a := r.Get(name); a != nil && a.Conversation != nil {
		return a.Conversation(line, state, child)
	}
	return nil
}

var builtins = func() *Registry {
	r, err := New(claude.Adapter(), codex.Adapter(), antigravity.Adapter(), codebuddy.Adapter(), pi.Adapter(), opencode.Adapter(), gemini.Adapter())
	if err != nil {
		panic(err)
	}
	return r
}()

func Get(name string) *agentapi.Adapter     { return builtins.Get(name) }
func All() []*agentapi.Adapter              { return builtins.All() }
func Adapters() iter.Seq[*agentapi.Adapter] { return builtins.Adapters() }
func Decode(name string, line []byte, state *agentapi.Context, child bool) []agentapi.Message {
	return builtins.Decode(name, line, state, child)
}
func Names(include func(*agentapi.Adapter) bool) []string {
	var out []string
	for _, a := range builtins.ordered {
		if include(a) {
			out = append(out, a.Name)
		}
	}
	return out
}
