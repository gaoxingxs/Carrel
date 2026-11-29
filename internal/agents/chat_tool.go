package agents

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// toolTargetKeys are the fields of a tool's input that name what it works
// on, the most telling first: a file, a command, a pattern, a page.
var toolTargetKeys = []string{"file_path", "notebook_path", "filePath", "command", "cmd", "pattern", "query", "url", "path", "file", "CommandLine", "Path", "TargetFile", "toolSummary", "description", "prompt"}

// toolTargetFields find the same fields in an input that does not decode,
// as one cut short.
var toolTargetFields = func() []*regexp.Regexp {
	res := make([]*regexp.Regexp, len(toolTargetKeys))
	for i, k := range toolTargetKeys {
		res[i] = regexp.MustCompile(`"` + k + `"\s*:\s*("(?:[^"\\]|\\.)*")`)
	}
	return res
}()

// patchFile finds the files an apply_patch input changes.
var patchFile = regexp.MustCompile(`(?m)^\*\*\* (?:Update|Add|Delete) File: (.+)$`)

// toolTargetLimit bounds the input decoded for a target; a larger one, as a
// file written whole, is searched only at its start, where its path is.
const toolTargetLimit = 64 << 10

// ToolTarget is what a tool call works on, in one line: the file it reads
// or edits, the command it runs, the pattern it searches for. It is "" when
// the input names none. It runs while indexing, so it stays cheap.
func ToolTarget(input string) string {
	head := input
	if len(head) > toolTargetLimit {
		head = head[:4096]
	}
	if m := patchFile.FindAllStringSubmatch(head, -1); m != nil {
		t := strings.TrimSpace(m[0][1])
		if len(m) > 1 {
			t += " +" + strconv.Itoa(len(m)-1)
		}
		return targetLine(t)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(head), &fields) == nil {
		// A patch given as a field, as Codex and Pi pass one.
		for _, k := range []string{"patch", "input"} {
			var s string
			if json.Unmarshal(fields[k], &s) == nil && patchFile.MatchString(s) {
				return ToolTarget(s)
			}
		}
		for _, k := range toolTargetKeys {
			if t := targetValue(fields[k]); t != "" {
				return targetLine(t)
			}
		}
		return ""
	}
	for _, re := range toolTargetFields {
		if m := re.FindStringSubmatch(head); m != nil {
			var s string
			if json.Unmarshal([]byte(m[1]), &s) == nil && strings.TrimSpace(s) != "" {
				return targetLine(s)
			}
		}
	}
	return ""
}

// targetValue is a field's text: a string, or the last of an argv as Codex
// writes a command (["bash", "-lc", "go test ./..."]).
func targetValue(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var argv []string
	if json.Unmarshal(raw, &argv) == nil && len(argv) > 0 {
		return strings.TrimSpace(argv[len(argv)-1])
	}
	return ""
}

// targetLine is the first line of s that says something, its spaces
// collapsed and cut to a row's length.
func targetLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			s = line
			break
		}
	}
	return cut(strings.Join(strings.Fields(s), " "), 200)
}
