package remote

import "testing"

func TestBoardSnapshotDoesNotAliasCaller(t *testing.T) {
	s := &Server{}
	b := Board{Agents: []Agent{{ID: "agent", Title: "before"}}}
	s.SetBoard(b)
	b.Agents[0].Title = "after"
	s.SetBoard(b)
	if s.boardValue.Agents[0].Title != "after" {
		t.Fatal("mutated caller data hid an update")
	}
	if n := testing.AllocsPerRun(100, func() { s.SetBoard(b) }); n != 0 {
		t.Fatalf("unchanged board allocated %v times", n)
	}
}

func BenchmarkUnchangedBoard(b *testing.B) {
	s := &Server{}
	board := Board{Agents: make([]Agent, 1000)}
	for i := range board.Agents {
		board.Agents[i] = Agent{ID: "agent", Title: "reading source", State: "working"}
	}
	s.SetBoard(board)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s.SetBoard(board)
	}
}
