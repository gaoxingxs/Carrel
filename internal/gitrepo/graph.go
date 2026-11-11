package gitrepo

import "slices"

type Edge struct {
	From, To int
	Color    int
}
type GraphRow struct {
	Commit             Commit
	Lane, Color, Width int
	Edges              []Edge
}

// Layout follows parent hashes rather than inventing edges from commit order.
// Each edge goes from the middle of this row to the middle of the next.
func Layout(commits []Commit) []GraphRow {
	type lane struct {
		hash  string
		color int
	}
	lanes := []lane{}
	rows := make([]GraphRow, 0, len(commits))
	nextColor := 0
	for _, commit := range commits {
		idx := slices.IndexFunc(lanes, func(l lane) bool { return l.hash == commit.Hash })
		if idx < 0 {
			idx = len(lanes)
			lanes = append(lanes, lane{commit.Hash, nextColor})
			nextColor++
		}
		before := slices.Clone(lanes)
		row := GraphRow{Commit: commit, Lane: idx, Color: lanes[idx].color, Width: len(lanes)}
		lanes = slices.Delete(lanes, idx, idx+1)
		for j, parent := range commit.Parents {
			if slices.IndexFunc(lanes, func(l lane) bool { return l.hash == parent }) < 0 {
				col := row.Color
				if j > 0 {
					col = nextColor
					nextColor++
				}
				at := min(idx+j, len(lanes))
				lanes = slices.Insert(lanes, at, lane{parent, col})
			}
		}
		for from, l := range before {
			if from == idx {
				continue
			}
			to := slices.IndexFunc(lanes, func(x lane) bool { return x.hash == l.hash })
			if to >= 0 {
				row.Edges = append(row.Edges, Edge{from, to, l.color})
			}
		}
		for _, parent := range commit.Parents {
			to := slices.IndexFunc(lanes, func(l lane) bool { return l.hash == parent })
			if to >= 0 {
				row.Edges = append(row.Edges, Edge{idx, to, lanes[to].color})
			}
		}
		row.Width = max(row.Width, len(lanes))
		rows = append(rows, row)
	}
	return rows
}
