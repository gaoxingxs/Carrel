package agentapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
)

// Message keeps the source's full text and tool identity. The compact
// phone Entry remains a separate projection; display limits never change this.
type Message struct {
	ID, ParentID, Kind, Text, Tool, CallID string
	At                                     int64
	Error                                  bool
	// Attachment is an attachment's encoded picture as the transcript holds it,
	// decoded only when a reader asks (Image), never while indexing.
	Attachment ImageSource
}

// ImageSource is where an image block keeps its data: Claude Code's base64
// source, Pi's data and mime type, or a Codex data URL.
type ImageSource struct {
	Source, Data, URL json.RawMessage
}

// Image decodes an attachment's picture: the bytes of a PNG, JPEG, GIF or
// WebP file. An image the transcript only links to is an error.
func (m Message) Image() ([]byte, error) {
	if m.Kind != "attachment" {
		return nil, errors.New("not an image")
	}
	encoded := ""
	var source struct{ Type, Data string }
	if json.Unmarshal(m.Attachment.Source, &source) == nil && source.Data != "" {
		encoded = source.Data
	}
	if encoded == "" {
		_ = json.Unmarshal(m.Attachment.Data, &encoded)
	}
	if encoded == "" {
		var url string
		if json.Unmarshal(m.Attachment.URL, &url) != nil {
			var nested struct{ URL string }
			_ = json.Unmarshal(m.Attachment.URL, &nested)
			url = nested.URL
		}
		if head, data, ok := strings.Cut(url, ","); ok && strings.HasPrefix(head, "data:") && strings.HasSuffix(head, ";base64") {
			encoded = data
		}
	}
	if encoded == "" {
		return nil, errors.New("the image is not in the transcript")
	}
	return base64.StdEncoding.DecodeString(encoded)
}
