package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"

	"carrel/internal/agentapi"
	"carrel/internal/agentregistry"
)

const activityWindow = 256 << 10

// Activity is a bounded description of the latest observed work. Completed
// tool calls remain in the past tense until another record replaces them.
type Activity struct {
	State, Tool, Target, Text string
	At                        int64
}

type activityCall struct {
	id, session string
	value       Activity
}

// ActivityReader reads only a recent tail on first use, then appended bytes.
// It retains no message history and is owned by one background worker.
type ActivityReader struct {
	Agent, Path   string
	Value         Activity
	BytesRead     int64
	info          os.FileInfo
	offset        int64
	modified      int64
	boundary      [32]byte
	partial       []byte
	skip          bool
	pending       []activityCall
	storeStamp    string
	storeRevision string
}

func (r *ActivityReader) Scan(ctx context.Context) error {
	if store := transcriptStore(r.Agent); store != nil {
		stamp, err := store.Fingerprint(r.Path)
		if err != nil {
			r.Value = Activity{}
			return err
		}
		if stamp == r.storeStamp {
			return nil
		}
		records, err := store.Index(ctx, r.Path)
		if err != nil {
			return err
		}
		revision := storeRevision(records)
		if revision == r.storeRevision {
			r.storeStamp = stamp
			return nil
		}
		var next = ActivityReader{Agent: r.Agent, Path: r.Path}
		_, size, err := readStoreRecords(ctx, r.Agent, r.Path, activityWindow, records, func(b []byte) { next.accept(b, 0) })
		if err != nil {
			return err
		}
		r.Value, r.pending = next.Value, next.pending
		r.BytesRead += size
		r.storeStamp = stamp
		r.storeRevision = revision
		return nil
	}
	f, err := os.Open(r.Path)
	if err != nil {
		r.Value, r.pending = Activity{}, nil
		r.info = nil
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if r.info != nil && os.SameFile(r.info, info) && info.Size() == r.offset && info.ModTime().UnixNano() == r.modified {
		return nil
	}
	reset := r.info == nil || !os.SameFile(r.info, info) || info.Size() < r.offset || info.Size()-r.offset > activityWindow
	if !reset {
		reset = chatDigest(f, max(0, r.offset-256), r.offset) != r.boundary || info.Size() == r.offset
	}
	if reset {
		r.offset = max(0, info.Size()-activityWindow)
		r.partial, r.pending, r.Value = nil, nil, Activity{}
		r.skip = r.offset > 0
	}
	if _, err := f.Seek(r.offset, io.SeekStart); err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(f, min(activityWindow, info.Size()-r.offset)))
	if err != nil {
		return err
	}
	r.BytesRead += int64(len(data))
	r.offset += int64(len(data))
	r.info, r.modified = info, info.ModTime().UnixNano()
	r.boundary = chatDigest(f, max(0, r.offset-256), r.offset)
	for len(data) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		end := bytes.IndexByte(data, '\n')
		n := len(data)
		if end >= 0 {
			n = end + 1
		}
		if !r.skip {
			if len(r.partial)+n > activityWindow {
				r.partial, r.skip = nil, true
				// An oversized result may complete the visible tool. Do not
				// leave it labelled running when its record was skipped.
				r.Value, r.pending = Activity{}, nil
			} else {
				r.partial = append(r.partial, data[:n]...)
			}
		}
		data = data[n:]
		if end >= 0 {
			if !r.skip {
				r.accept(bytes.TrimSpace(r.partial), info.ModTime().UnixMilli())
			}
			r.partial, r.skip = nil, false
		}
	}
	return nil
}

func (r *ActivityReader) accept(line []byte, fallback int64) {
	o := agentapi.ActivityObservation{}
	if a := agentregistry.Get(r.Agent); a != nil && a.Activity != nil {
		o = a.Activity(line)
	}
	if o.Skip {
		return
	}
	at := o.At
	if at == 0 {
		at = fallback
	}
	if o.Handled {
		if o.State != "" {
			if o.State != "finished" || r.Value.State != "finished" {
				r.Value = Activity{State: o.State, At: at}
			}
			if o.State == "finished" && r.Value.Text == "" {
				r.Value.Text = activityText(o.Text, 320)
			}
			r.pending = nil
		}
		return
	}
	final := o.Final
	messages := ChatLine(r.Agent, line)
	for _, m := range messages {
		switch m.Kind {
		case "user":
			r.Value, r.pending = Activity{State: "processing", At: at}, nil
		case "agent":
			// Commentary is useful progress; never expose reasoning records.
			if final || len(r.pending) == 0 {
				r.Value = Activity{State: "progress", Text: activityText(m.Text, 320), At: at}
			}
		case "tool":
			value := Activity{State: "running", Tool: activityTool(m.Tool), Target: ToolTarget(m.Text), At: at}
			if value.Tool == "exec" {
				// Codex code-mode wraps actual tools in a script. Inspect literal
				// names and arguments only; no script is ever evaluated.
				if call := activityScriptTool.FindStringSubmatch(m.Text); call != nil {
					value.Tool = activityTool(call[1])
					input := m.Text[strings.Index(m.Text, call[0])+len(call[0]):]
					if literal := activityScriptLiteral.FindStringSubmatch(input); literal != nil {
						if text, err := strconv.Unquote(literal[1]); err == nil {
							value.Target = ToolTarget(text)
						}
					} else if arg := activityScriptArg.FindStringSubmatch(input); arg != nil {
						value.Target, _ = strconv.Unquote(arg[1])
					}
				}
			}
			value.Tool, value.Target = activityText(value.Tool, 120), activityText(value.Target, 320)
			// A poll of a yielded command continues that command's description.
			session := activitySession(m.Text)
			for i := 0; i < len(r.pending); i++ {
				p := r.pending[i]
				if p.id == m.CallID || session != "" && p.session == session {
					if p.session == session && session != "" {
						value.Tool, value.Target = p.value.Tool, p.value.Target
					}
					r.pending = append(r.pending[:i], r.pending[i+1:]...)
					i--
				}
			}
			if len(r.pending) >= 32 {
				r.pending = r.pending[1:]
			}
			r.pending = append(r.pending, activityCall{id: m.CallID, session: session, value: value})
			r.Value = value
		case "result":
			found := -1
			for i, p := range r.pending {
				if p.id == m.CallID && m.CallID != "" {
					found = i
					break
				}
			}
			if found < 0 {
				continue
			}
			p := r.pending[found]
			p.value.State, p.value.At = "completed", at
			if m.Error || activityFailed(m.Text) {
				p.value.State = "failed"
			} else if session := activitySession(m.Text); session != "" && activityRunning(m.Text) {
				p.session, p.value.State = session, "running"
				r.pending[found] = p
				r.Value = r.pending[len(r.pending)-1].value
				continue
			}
			r.pending = append(r.pending[:found], r.pending[found+1:]...)
			r.Value = p.value
			if len(r.pending) > 0 {
				r.Value = r.pending[len(r.pending)-1].value
			}
		}
	}
	if final {
		r.pending = nil
		r.Value.State, r.Value.At = "finished", at
		// A final reply cannot keep a prior tool's running description.
		r.Value.Tool, r.Value.Target = "", ""
	}
}

func activityText(s string, limit int) string {
	// A small substring must not retain the full tool input or reply.
	return strings.Clone(cut(strings.Join(strings.Fields(s), " "), limit))
}

func activityTool(name string) string { return strings.TrimPrefix(name, "functions.") }

var activityScriptTool = regexp.MustCompile(`\btools\.([a-zA-Z_][a-zA-Z0-9_]*)\s*\(`)
var activityScriptLiteral = regexp.MustCompile(`^\s*("(?:[^"\\]|\\.)*")`)
var activityScriptArg = regexp.MustCompile(`(?:"?(?:cmd|command|file_path|filePath|path|query|pattern)"?)\s*:\s*("(?:[^"\\]|\\.)*")`)
var activityExit = regexp.MustCompile(`(?m)^(?:Process exited with code|Exit code:)\s*(-?\d+)\s*$`)
var activitySessionField = regexp.MustCompile(`"?(session_id|cell_id)"?\s*:\s*("[^"\n]+"|\d+)`)
var activitySessionLine = regexp.MustCompile(`(?i)(?:running with (cell|session) ID|Session ID:)\s*([a-zA-Z0-9_-]+)`)

func activitySession(text string) string {
	return activityNestedText(text, 0, func(text string) string {
		if m := activitySessionField.FindStringSubmatch(text); m != nil {
			return m[1] + ":" + strings.Trim(m[2], `"`)
		}
		if m := activitySessionLine.FindStringSubmatch(text); m != nil {
			kind := "session_id"
			if strings.EqualFold(m[1], "cell") {
				kind = "cell_id"
			}
			return kind + ":" + m[2]
		}
		return ""
	})
}

func activityRunning(text string) bool {
	return activityNestedText(text, 0, func(text string) string {
		var output struct {
			Session json.RawMessage `json:"session_id"`
			Exit    *int            `json:"exit_code"`
		}
		if strings.Contains(strings.ToLower(text), "running with") || json.Unmarshal([]byte(text), &output) == nil && len(output.Session) > 0 && string(output.Session) != "null" && output.Exit == nil {
			return "running"
		}
		return ""
	}) != ""
}

// Code-mode returns tool results as text blocks, sometimes containing JSON.
// Traverse only those envelopes, never arbitrary fields in a tool's stdout.
func activityNestedText(text string, depth int, match func(string) string) string {
	if depth > 4 || text == "" {
		return ""
	}
	if got := match(text); got != "" {
		return got
	}
	var plain string
	if json.Unmarshal([]byte(text), &plain) == nil {
		return activityNestedText(plain, depth+1, match)
	}
	var block struct {
		Content json.RawMessage
		Text    string
	}
	if json.Unmarshal([]byte(text), &block) == nil {
		if got := activityNestedText(block.Text, depth+1, match); got != "" {
			return got
		}
		return activityNestedText(string(block.Content), depth+1, match)
	}
	var list []json.RawMessage
	if json.Unmarshal([]byte(text), &list) == nil {
		for _, item := range list {
			if got := activityNestedText(string(item), depth+1, match); got != "" {
				return got
			}
		}
	}
	return ""
}

func activityFailed(text string) bool {
	return activityResultFailed([]byte(text), 0)
}

func activityResultFailed(data []byte, depth int) bool {
	if depth > 4 {
		return false
	}
	var text string
	if json.Unmarshal(data, &text) == nil {
		return activityResultFailed([]byte(text), depth+1)
	}
	var result struct {
		IsError bool            `json:"isError"`
		Error   bool            `json:"is_error"`
		Exit    *int            `json:"exit_code"`
		Content json.RawMessage `json:"content"`
		Text    string          `json:"text"`
	}
	if json.Unmarshal(data, &result) == nil {
		if result.IsError || result.Error || result.Exit != nil && *result.Exit != 0 {
			return true
		}
		return len(result.Content) > 0 && activityResultFailed(result.Content, depth+1) || result.Text != "" && activityResultFailed([]byte(result.Text), depth+1)
	}
	var list []json.RawMessage
	if json.Unmarshal(data, &list) == nil {
		for _, item := range list {
			if activityResultFailed(item, depth+1) {
				return true
			}
		}
	}
	if m := activityExit.FindSubmatch(data); m != nil {
		code, _ := strconv.Atoi(string(m[1]))
		return code != 0
	}
	return false
}
