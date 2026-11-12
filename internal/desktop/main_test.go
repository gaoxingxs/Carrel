package desktop

import (
	"os"
	"testing"

	"agentdesk/internal/i18n"
	"agentdesk/internal/procjob"
)

// TestMain has the shells the tests start end with the test binary, as the
// window's do with it, rather than outlive a test that fails. The tests
// find controls by their Chinese names, which also checks that catalog.
func TestMain(m *testing.M) {
	procjob.Contain()
	i18n.Set("zh")
	os.Exit(m.Run())
}
