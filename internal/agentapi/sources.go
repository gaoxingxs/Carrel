package agentapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

type Record struct {
	Agent     string    `json:"agent"`
	ID        string    `json:"id"`
	Cwd       string    `json:"cwd"`
	Title     string    `json:"title"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
	Path      string    `json:"path"`
	TitleRank int       `json:"titleRank,omitempty"`
}

func (r Record) Key() string {
	h := sha256.Sum256([]byte(r.Agent + "\x00" + r.ID))
	return hex.EncodeToString(h[:16])
}

type Source struct {
	Path  string
	Depth int
}
type Sessions struct {
	Titles    func(root string) map[string]SessionTitle
	TitleFile func(root, path string) bool
	Index     func(root string) ([]Record, error)
	IndexFile func(root, path string) bool
	Watch     func(root string) []string
	Visible   func(Record) bool
	Sources   func(root string) []Source
	Match     func(path string) bool
	Update    func(Record, time.Time, ...[]byte) Record
	Metadata  func(path string) (Record, bool)
}

// UsageState contains only accounting state, never prompts or results. Its
// exported fields retain the existing gob cache's shape across this refactor.
type UsageState struct {
	Agent, Session, Cwd, Model, Turn string
	Previous                         *Counters
	Pending                          Counters
	PendingRecords                   map[string]Counters
	InheritedUntil                   int64
}
type Usage struct {
	Prepare  func(root string) map[string]string
	Init     func(*UsageState, string, string, map[string]string)
	Reset    func(*UsageState, *UsageState)
	Database *UsageDatabase
	Sources  func(root string) []Source
	Match    func(path string) bool
	Decode   func(*UsageState, []byte, int64) (*UsageEvent, error)
}

type Child struct {
	ID, CallID, Name, Task, State, Path string
	At                                  int64
	Embedded, RawMessage                bool
	Offset                              int64
	Length, Result                      int
}

func (s Child) Key() string {
	if s.ID != "" {
		return s.ID
	}
	return "call:" + s.CallID
}
func (s Child) Label() string {
	if s.Name != "" {
		return s.Name
	}
	if s.Task != "" {
		return s.Task
	}
	return s.ID
}

type ChildEvent struct {
	Child
	ExistingOnly bool
}
type ChildRecord struct {
	Line     []byte
	Offset   int64
	Length   int
	Path     string
	Embedded bool
	Messages []Message
}
type Children struct {
	Observe         func(ChildRecord) []ChildEvent
	ControlTool     func(string) bool
	ControlResult   func(string) []ChildEvent
	Directory       func(string) string
	Header          func([]byte) (Child, bool)
	Resolve         func(context.Context, string, Child) (string, error)
	HistoryStart    func([]byte) int64
	EmbeddedRecords func(Child) ([]json.RawMessage, []int64, error)
	Wrap            func([]byte) []byte
}

type SessionTitle struct {
	Name    string    `json:"thread_name"`
	ID      string    `json:"id"`
	Updated time.Time `json:"updated_at"`
}
