package conversationsearch

import "context"

// Retain publishes the complete catalog, never a search's project/filter scope.
// An in-flight search cannot recreate a deleted source on its next batch.
func (s *Index) Retain(ids []string) {
	keep := make(map[string]bool, len(ids))
	for _, id := range ids {
		keep[id] = true
	}
	s.catalog.Store(&keep)
}

func (s *Index) retained(id string) bool {
	keep := s.catalog.Load()
	return keep == nil || (*keep)[id]
}

// Prune removes cached text and compacts freed pages. It runs off the UI
// thread on catalog removal/startup, never as part of a keystroke search.
func (s *Index) Prune(ctx context.Context) error {
	if err := s.acquire(ctx); err != nil {
		return err
	}
	defer func() { <-s.gate }()
	if err := s.open(ctx); err != nil {
		return err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM sources")
	if err != nil {
		return err
	}
	var removed []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		if !s.retained(id) {
			removed = append(removed, id)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(removed) == 0 {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range removed {
		if err := s.deleteMessages(ctx, tx, id, ""); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sources WHERE id=?", id); err != nil {
			return err
		}
		delete(s.stamps, id)
		delete(s.checked, id)
		delete(s.versions, id)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// FTS content is empty, but compact its old postings too. VACUUM reclaims
	// the file and clears free pages from databases created before secure_delete.
	_, err = s.db.ExecContext(ctx, "INSERT INTO grams(grams) VALUES('optimize'); VACUUM; PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}
