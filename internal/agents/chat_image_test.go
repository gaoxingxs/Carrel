package agents

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestChatImageDecodesEachTranscriptShape(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nrest")
	b64 := base64.StdEncoding.EncodeToString(png)
	for name, c := range map[string]struct {
		agent, line string
	}{
		"claude": {"Claude Code", `{"type":"user","uuid":"u","message":{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + b64 + `"}}]}}`},
		"pi":     {"Pi", `{"type":"message","id":"p","message":{"role":"user","content":[{"type":"image","data":"` + b64 + `","mimeType":"image/png"}]}}`},
		"codex":  {"Codex", `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,` + b64 + `"}]}}`},
	} {
		got := ChatLine(c.agent, []byte(c.line))
		if len(got) != 1 || got[0].Kind != "attachment" {
			t.Fatalf("%s: %+v", name, got)
		}
		data, err := got[0].Image()
		if err != nil || !bytes.Equal(data, png) {
			t.Errorf("%s: %q, %v", name, data, err)
		}
	}
	if _, err := (ChatMessage{Kind: "agent"}).Image(); err == nil {
		t.Error("a text message gave an image")
	}
}
