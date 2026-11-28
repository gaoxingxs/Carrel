package agentapi

// Context is the latest model/context observation, separate from billable usage.
type Context struct {
	Model, Provider, Effort string
	Used, Capacity          int64
	HasUsage                bool
}
