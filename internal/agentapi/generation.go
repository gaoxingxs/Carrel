package agentapi

// Generation builds a constrained, explicitly requested one-shot invocation.
// The execution service retains timeout, process isolation and output bounds.
type Generation struct {
	// Order preserves the generator chooser preference independently of launch order.
	Order          int
	AllowedOptions []string
	Packages       []string
	Help           []string
	Arguments      func(options []string, output string) (args, required []string)
	Prepare        func(call func(string, ...string) (string, error), options []string) ([]string, error)
	Result         func(stdout, output string) (string, error)
}
