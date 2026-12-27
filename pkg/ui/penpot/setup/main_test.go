package setup

import (
	"os"
	"testing"

	"Dendrite/pkg/dotenv"
)

// TestMain keeps the developer's own Penpot and access token out of the tests.
func TestMain(m *testing.M) {
	_ = os.Setenv(dotenv.EnvDisable, "off")
	os.Exit(m.Run())
}
