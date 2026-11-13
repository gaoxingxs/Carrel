package desktop

import (
	"errors"
	"os"
	"testing"

	"carrel/internal/i18n"
	"carrel/internal/procjob"
)

// TestMain has the shells the tests start end with the test binary, as the
// window's do with it, rather than outlive a test that fails. The tests
// find controls by their Chinese names, which also checks that catalog.
func TestMain(m *testing.M) {
	procjob.Contain()
	i18n.Set("zh")
	// The shell draws file icons once the app runs, which tests do not.
	fileIcon = func(string, int) ([]byte, error) { return nil, errors.New("no shell") }
	os.Exit(m.Run())
}
