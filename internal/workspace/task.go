package workspace

import "time"

// Task starts as an unassigned note. Its checkout survives completion and
// failed agent launches, so retrying never discards work or creates a second tree.
type Task struct {
	ID            string      `json:"id"`
	Title         string      `json:"title"`
	Notes         string      `json:"notes,omitempty"`
	Quadrant      int         `json:"quadrant"`
	Done          bool        `json:"done,omitempty"`
	Created       time.Time   `json:"created"`
	ProjectID     string      `json:"projectId,omitempty"`
	Worktree      string      `json:"worktree,omitempty"`
	Agent         string      `json:"agent,omitempty"`
	TerminalID    string      `json:"terminalId,omitempty"`
	SessionID     string      `json:"sessionId,omitempty"`
	Started       time.Time   `json:"started,omitempty"`
	Status        string      `json:"status,omitempty"`
	StatusMessage string      `json:"statusMessage,omitempty"`
	Updated       time.Time   `json:"updated,omitempty"`
	History       []TaskEvent `json:"history,omitempty"`
	// Merge is replaced as a whole so queued save snapshots remain immutable.
	Merge *TaskMerge `json:"merge,omitempty"`
}

type TaskMerge struct {
	SourceHead   string `json:"sourceHead"`
	TargetHead   string `json:"targetHead"`
	TargetBranch string `json:"targetBranch"`
}

// TaskEvent records meaningful transitions, not terminal output. Keep at most
// 64 entries per task; a new slice on each change keeps save snapshots immutable.
type TaskEvent struct {
	Status  string    `json:"status"`
	Message string    `json:"message,omitempty"`
	At      time.Time `json:"at"`
}

func (t *Task) RecordStatus(status, message string, at time.Time) bool {
	if t.Status == status && t.StatusMessage == message {
		return false
	}
	if t.Status != status {
		start := max(0, len(t.History)-63)
		history := make([]TaskEvent, 0, len(t.History)-start+1)
		history = append(history, t.History[start:]...)
		t.History = append(history, TaskEvent{Status: status, Message: message, At: at})
	}
	t.Status, t.StatusMessage, t.Updated = status, message, at
	return true
}

func (s *State) Task(id string) *Task {
	for i := range s.Tasks {
		if s.Tasks[i].ID == id {
			return &s.Tasks[i]
		}
	}
	return nil
}
