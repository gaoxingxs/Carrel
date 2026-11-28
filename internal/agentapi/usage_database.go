package agentapi

import "context"

type UsageDatabase struct {
	Path        func(root string) string
	Fingerprint func(path string) (string, error)
	Read        func(context.Context, *UsageDatabaseState) (int64, error)
}
type UsageDatabaseState struct {
	Path, Model string
	Watermark   int64
	Events      map[string]UsageEvent
}
