package usage

import (
	"context"
	"os"

	"carrel/internal/agentadapters/opencode"
	"carrel/internal/agentapi"
	"carrel/internal/agentregistry"
)

var errMissingTime = agentapi.ErrMissingTime

func openCodeEvent(id, session, cwd string, created int64, data []byte) (*Event, error) {
	return opencode.UsageEvent(id, session, cwd, created, data)
}
func (i *Index) scanDatabases(ctx context.Context, s *Snapshot, seen map[string]bool) {
	for a := range agentregistry.Adapters() {
		if a.Usage == nil || a.Usage.Database == nil {
			continue
		}
		root := i.Roots.For(a.ID)
		if root == "" {
			continue
		}
		db := a.Usage.Database
		path := db.Path(root)
		stamp, err := db.Fingerprint(path)
		if os.IsNotExist(err) {
			continue
		}
		seen[path] = true
		if err != nil {
			s.Diagnostics = append(s.Diagnostics, Diagnostic{path, err.Error()})
			continue
		}
		s.Stats.Files++
		st := i.files[path]
		if st == nil {
			st = i.load(path, a.Name)
			i.files[path] = st
		}
		if st.DBStamp == stamp {
			continue
		}
		s.Stats.Changed++
		state := agentapi.UsageDatabaseState{Path: path, Model: st.Parser.Model, Watermark: st.Watermark, Events: st.Events}
		count, err := db.Read(ctx, &state)
		s.Stats.Bytes += count
		if err != nil {
			s.Diagnostics = append(s.Diagnostics, Diagnostic{path, err.Error()})
			continue
		}
		st.Parser.Model, st.Watermark, st.Events = state.Model, state.Watermark, state.Events
		st.DBStamp = stamp
		if err = i.save(st); err != nil {
			st.DBStamp = ""
			s.Diagnostics = append(s.Diagnostics, Diagnostic{path, err.Error()})
		}
	}
}

func sqliteURI(path string) string { return opencode.SQLiteURI(path) }
