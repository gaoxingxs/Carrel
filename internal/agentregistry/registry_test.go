package agentregistry_test

import (
	"encoding/json"
	"reflect"
	"sync"
	"testing"

	"carrel/internal/agentapi"
	"carrel/internal/agentregistry"
	"carrel/internal/agents"
)

// Only this definition and registration are needed for a new transcript
// format. Exercise the same dispatch and phone projection used in production.
func TestNewAgentUsesSharedDecodeAndPhoneProjection(t *testing.T) {
	adapter := agentapi.Adapter{ID: "fixture", Name: "Fixture CLI", Aliases: []string{"Old Fixture"}, Conversation: func(line []byte, state *agentapi.Context, child bool) []agentapi.Message {
		var record struct{ Role, Text, Model string }
		if json.Unmarshal(line, &record) != nil {
			return nil
		}
		if state != nil {
			state.Model = record.Model
		}
		return []agentapi.Message{{Kind: record.Role, Text: record.Text, At: 17}}
	}}
	r, err := agentregistry.New(adapter)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"fixture", "Fixture CLI", "Old Fixture"} {
		var state agentapi.Context
		messages := r.Decode(name, []byte(`{"Role":"agent","Text":"hello","Model":"test"}`), &state, false)
		if state.Model != "test" {
			t.Fatalf("context: %+v", state)
		}
		if got := agents.PhoneEntries(messages); !reflect.DeepEqual(got, []agents.Entry{{Kind: "agent", Text: "hello", At: 17}}) {
			t.Fatalf("projection: %+v", got)
		}
	}
	if got := r.Get("fixture").Capabilities(); got != (agentapi.Capabilities{Conversation: true}) {
		t.Fatalf("invented capabilities: %+v", got)
	}
	if r.Decode("missing", nil, nil, false) != nil || agentregistry.Get("fixture") != nil {
		t.Fatal("unknown fallback or registry isolation")
	}
	var wg sync.WaitGroup
	for _, model := range []string{"first", "second"} {
		wg.Go(func() {
			var ctx agentapi.Context
			b, _ := json.Marshal(map[string]string{"Model": model})
			r.Decode("fixture", b, &ctx, false)
			if ctx.Model != model {
				t.Errorf("shared state: %s", ctx.Model)
			}
		})
	}
	wg.Wait()
}

func TestRegistryRejectsAmbiguousAndIncompleteDefinitions(t *testing.T) {
	for _, defs := range [][]agentapi.Adapter{
		{{Name: "Empty"}},
		{{ID: "a", Name: "Same"}, {ID: "b", Name: "Same"}},
		{{ID: "a", Name: "First", Aliases: []string{"old"}}, {ID: "old", Name: "Second"}},
		{{ID: "a", Name: "First", Aliases: []string{""}}},
		{{ID: "a", Name: "A", Input: &agentapi.Input{}}},
		{{ID: "a", Name: "A", Transcript: &agentapi.Transcript{}}},
		{{ID: "a", Name: "A", Sessions: &agentapi.Sessions{}}},
		{{ID: "a", Name: "A", Usage: &agentapi.Usage{}}},
		{{ID: "a", Name: "A", Generate: &agentapi.Generation{}}},
	} {
		if _, err := agentregistry.New(defs...); err == nil {
			t.Fatalf("accepted %+v", defs)
		}
	}
}

func TestRegistrationCopiesDefinitionsAndLookupDoesNoIO(t *testing.T) {
	a := agentapi.Adapter{ID: "a", Name: "A", Aliases: []string{"old"}, Root: func(string, func(string) string) string { panic("lookup read environment") }, Launch: agentapi.Launch{Resume: []string{"resume"}}, Commands: &agentapi.Commands{Model: "/model", Builtins: []agentapi.Command{{Name: "help"}}}}
	r, err := agentregistry.New(a)
	if err != nil {
		t.Fatal(err)
	}
	a.Aliases[0] = "new"
	a.Launch.Resume[0] = "changed"
	a.Commands.Model = "/bad"
	a.Commands.Builtins[0].Name = "bad"
	got := r.Get("old")
	if got == nil || got.Launch.Resume[0] != "resume" || got.Commands.Model != "/model" || got.Commands.Builtins[0].Name != "help" {
		t.Fatal("caller mutated registration")
	}
	list := r.All()
	list[0] = nil
	if r.Get("a") == nil {
		t.Fatal("caller mutated order")
	}
	if n := testing.AllocsPerRun(100, func() {
		_ = r.Get("a").Capabilities()
		for a := range r.Adapters() {
			_ = a.ID
		}
	}); n != 0 {
		t.Fatalf("lookup allocates: %v", n)
	}
}

func TestBuiltinCapabilitiesRemainIndependent(t *testing.T) {
	for _, name := range []string{"Claude Code", "Codex", "CodeBuddy Code", "Pi"} {
		a := agentregistry.Get(name)
		c := a.Capabilities()
		if !c.Conversation || !c.Input || !c.Sessions || !c.Children || !c.Usage || !c.Generation || !c.Diagnostics || !c.Activity {
			t.Fatalf("%s: %+v", name, c)
		}
	}
	agy := agentregistry.Get("antigravity").Capabilities()
	if !agy.Sessions || !agy.Usage || !agy.Conversation || !agy.Input || !agy.Activity || agy.Children || agy.Generation || agy.Diagnostics || agy.Commands {
		t.Fatalf("Antigravity capabilities: %+v", agy)
	}
	open := agentregistry.Get("opencode").Capabilities()
	if !open.Usage || !open.Conversation || !open.Sessions || !open.Input || !open.Activity || open.Children || open.Generation || open.Diagnostics || open.Commands {
		t.Fatalf("OpenCode capabilities: %+v", open)
	}
	if !agentregistry.Get("Gemini CLI").Retired || !agentregistry.Get("gemini").Capabilities().Resume {
		t.Fatal("retired sessions lost resume")
	}
	if agentregistry.Get("unknown").Capabilities() != (agentapi.Capabilities{}) {
		t.Fatal("unknown capabilities")
	}
}
