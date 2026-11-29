package agentregistry

import (
	"errors"
	"slices"

	"carrel/internal/agentapi"
)

func copyOf[T any](v *T) *T {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

// Copy caller-owned collections once at registration, never during lookup.
func clone(a agentapi.Adapter) agentapi.Adapter {
	a.Aliases = slices.Clone(a.Aliases)
	a.Launch.Resume = slices.Clone(a.Launch.Resume)
	a.Launch.Executables = slices.Clone(a.Launch.Executables)
	a.Launch.Packages = slices.Clone(a.Launch.Packages)
	a.Input = copyOf(a.Input)
	a.Transcript = copyOf(a.Transcript)
	a.Sessions = copyOf(a.Sessions)
	a.Children = copyOf(a.Children)
	a.Commands = copyOf(a.Commands)
	if a.Commands != nil {
		a.Commands.Builtins = slices.Clone(a.Commands.Builtins)
	}
	a.Usage = copyOf(a.Usage)
	if a.Usage != nil {
		a.Usage.Database = copyOf(a.Usage.Database)
	}
	a.Generate = copyOf(a.Generate)
	if a.Generate != nil {
		a.Generate.AllowedOptions = slices.Clone(a.Generate.AllowedOptions)
		a.Generate.Packages = slices.Clone(a.Generate.Packages)
		a.Generate.Help = slices.Clone(a.Generate.Help)
	}
	return a
}

func validate(a agentapi.Adapter) error {
	if c := a.Transcript; c != nil && (a.Conversation == nil || c.Fingerprint == nil || c.Index == nil || c.Read == nil || c.Mark == nil || c.Receipt == nil) {
		return errors.New("stored transcripts need a decoder, index, reader and receipt policies")
	}
	if c := a.Input; c != nil && (c.Payload == nil || c.Settle == nil) {
		return errors.New("input needs payload and settle policies")
	}
	if c := a.Sessions; c != nil {
		if c.Index == nil && (c.Sources == nil || c.Match == nil || c.Update == nil) {
			return errors.New("sessions need an index or sources, match and update")
		}
		if (c.Titles == nil) != (c.TitleFile == nil) {
			return errors.New("titles need both reader and file matcher")
		}
	}
	if c := a.Usage; c != nil {
		if c.Database == nil && (c.Decode == nil || c.Sources == nil || c.Match == nil) {
			return errors.New("usage needs a database reader or sources, match and decoder")
		}
		if d := c.Database; d != nil && (d.Path == nil || d.Fingerprint == nil || d.Read == nil) {
			return errors.New("database usage needs path, fingerprint and reader")
		}
	}
	if c := a.Children; c != nil {
		if c.Observe == nil {
			return errors.New("children need an observer")
		}
		if (c.Directory == nil) != (c.Header == nil) || (c.EmbeddedRecords == nil) != (c.Wrap == nil) {
			return errors.New("incomplete child reader")
		}
	}
	if c := a.Generate; c != nil && (c.Arguments == nil || c.Result == nil) {
		return errors.New("generation needs arguments and result reader")
	}
	return nil
}
