// Package agentapi contains provider-independent contracts. Implementations
// describe CLI behavior; callers own processes, scheduling, caches and UI.
package agentapi

import "time"

type ID string

// Adapter is immutable after registration. Nil capabilities are unsupported,
// rather than a second list of flags that can drift from their implementations.
type Adapter struct {
	ID           ID
	Name         string
	Aliases      []string
	Retired      bool
	Root         func(home string, env func(string) string) string
	Launch       Launch
	Conversation Decoder
	Transcript   *Transcript
	Input        *Input
	Commands     *Commands
	Diagnostic   func(string) Diagnostic
	Activity     func([]byte) ActivityObservation
	Sessions     *Sessions
	Children     *Children
	Usage        *Usage
	Generate     *Generation
}

type Launch struct {
	Instructions                           func(argv []string, text string, configured *bool) []string
	Program, AddDir, Brief, SessionFlag    string
	Resume                                 []string
	Executables, Packages                  []string
	PrintFlag, ContinueFlag, ResumeCommand string
	Prompt                                 func(string) []string
	ExtraDirs                              func([]string) []string
	Title                                  func(string, string) string
}

type Decoder func(line []byte, context *Context, child bool) []Message

type Input struct {
	Payload func(platform, text string) string
	Settle  func(platform, payload string) time.Duration
	Receipt func([]byte, string) bool
}

type Command struct{ Name, Description string }
type CommandSource struct {
	Path, Prefix, Separator string
	Skills                  bool
}
type Commands struct {
	Builtins           []Command
	Sources            func(home, cwd string) []CommandSource
	SkillSources       func(home, cwd string) []string
	Model, Effort      string
	EffortWhenReported bool
}

type Diagnostic struct {
	Text string
	Key  [32]byte
}

type Capabilities struct {
	Conversation bool `json:"conversation"`
	Input        bool `json:"input"`
	Resume       bool `json:"resume"`
	Sessions     bool `json:"sessions"`
	Commands     bool `json:"commands"`
	Model        bool `json:"model"`
	Effort       bool `json:"effort"`
	Diagnostics  bool `json:"diagnostics"`
	Activity     bool `json:"activity"`
	Children     bool `json:"children"`
	Usage        bool `json:"usage"`
	Generation   bool `json:"generation"`
}

func (a *Adapter) Capabilities() Capabilities {
	if a == nil {
		return Capabilities{}
	}
	c := Capabilities{Conversation: a.Conversation != nil, Input: a.Input != nil,
		Resume: len(a.Launch.Resume) > 0, Sessions: a.Sessions != nil, Commands: a.Commands != nil,
		Diagnostics: a.Diagnostic != nil, Activity: a.Activity != nil, Children: a.Children != nil, Usage: a.Usage != nil, Generation: a.Generate != nil}
	if a.Commands != nil {
		c.Model = a.Commands.Model != ""
		c.Effort = a.Commands.Effort != ""
	}
	return c
}
