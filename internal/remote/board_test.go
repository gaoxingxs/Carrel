package remote

import (
	"bytes"
	"testing"
)

func TestBoardPublishesThemeChangesWithoutAgentChanges(t *testing.T) {
	s := &Server{}
	b := Board{TerminalTheme: TerminalTheme{Background: "#fafafa", Foreground: "#202020"}}
	s.SetBoard(b)
	before := bytes.Clone(s.board)
	b.TerminalTheme.Background = "#101010"
	b.TerminalTheme.Foreground = "#eeeeee"
	b.TerminalTheme.Palette[7] = "#cccccc"
	s.SetBoard(b)
	if bytes.Equal(before, s.board) || s.boardValue.TerminalTheme != b.TerminalTheme {
		t.Fatal("theme update was lost while the agents stayed unchanged")
	}
	if n := testing.AllocsPerRun(100, func() { s.SetBoard(b) }); n != 0 {
		t.Fatalf("unchanged themed board allocated %v times", n)
	}
}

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
