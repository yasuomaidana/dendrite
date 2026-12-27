package drift

import (
	"os"
	"os/exec"
	"testing"

	"Dendrite/pkg/testmain"
)

// repository is a git repository the test projects are directories of: creating one for each case is slow.
var repository string

func TestMain(m *testing.M) {
	testmain.Run(m, func() (func(), error) {
		dir, err := os.MkdirTemp("", "dendrite-drift-")
		if err != nil {
			return nil, err
		}
		repository = dir
		return func() { _ = os.RemoveAll(dir) }, exec.Command("git", "-C", dir, "init", "-q").Run()
	})
}
