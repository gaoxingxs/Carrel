package agentapi

// Skip excludes metadata; Handled records explicit lifecycle events. Final is
// an observed reply boundary, never a timeout inferred by an adapter.
type ActivityObservation struct {
	Skip, Handled, Final bool
	At                   int64
	State, Text          string
}
