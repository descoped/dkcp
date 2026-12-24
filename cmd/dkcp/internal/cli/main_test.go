package cli

import (
	"os"
	"testing"

	"github.com/descoped/dkcp/cmd/dkcp/internal/truststate"
	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
)

// TestMain takes away the variables that turn a database on, so that no test writes one of the person who runs it.
func TestMain(m *testing.M) {
	os.Unsetenv(usage.EnvPath)
	os.Unsetenv(truststate.EnvPath)
	os.Exit(m.Run())
}
