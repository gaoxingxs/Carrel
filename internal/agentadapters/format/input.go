package format

import (
	"strings"
	"time"
)

func Paste(platform, text string) string {
	return "\x1b[200~" + strings.ReplaceAll(text, "\n", "\r") + "\x1b[201~"
}
func Settle(platform, payload string) time.Duration {
	perMS := 4096
	if platform == "windows" {
		perMS = 64
	}
	return time.Duration(500+len(payload)/perMS) * time.Millisecond
}
