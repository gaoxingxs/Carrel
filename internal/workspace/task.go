package workspace

import "time"

// Task starts as an unassigned note. Its checkout survives completion and
// failed agent launches, so retrying never discards work or creates a second tree.
type Task struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Notes      string    `json:"notes,omitempty"`
	Quadrant   int       `json:"quadrant"`
	Done       bool      `json:"done,omitempty"`
	Created    time.Time `json:"created"`
	ProjectID  string    `json:"projectId,omitempty"`
	Worktree   string    `json:"worktree,omitempty"`
	Agent      string    `json:"agent,omitempty"`
	TerminalID string    `json:"terminalId,omitempty"`
	SessionID  string    `json:"sessionId,omitempty"`
	Started    time.Time `json:"started,omitempty"`
}

func (s *State) Task(id string) *Task {
	for i := range s.Tasks {
		if s.Tasks[i].ID == id {
			return &s.Tasks[i]
		}
	}
	return nil
}
