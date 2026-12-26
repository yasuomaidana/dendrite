package backsync

import (
	"fmt"
	"os"
	"testing"

	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/rag"
	"Dendrite/pkg/sidecar"
	"Dendrite/pkg/testmain"
)

// The tests read the code with the real sidecars, because what they answer for formatting changes is the point.
// Nothing leaves the machine: no embedder is loaded and Penpot is a local server.
func TestMain(m *testing.M) {
	testmain.Run(m, func() (func(), error) {
		for _, name := range []string{rag.SidecarBinary, coreclient.BinaryName} {
			bin, err := sidecar.DefaultLocator().Locate(name)
			if err != nil {
				return nil, fmt.Errorf("these tests need %s: %w", name, err)
			}
			_ = os.Setenv(sidecar.EnvVar(name), bin)
		}
		home, err := os.MkdirTemp("", "backsync")
		if err != nil {
			return nil, err
		}
		for _, name := range []string{"HOME", "DENDRITE_HOME"} {
			_ = os.Setenv(name, home)
		}
		_ = os.Setenv("DENDRITE_RAG_EMBED_BACKEND", "none")
		return func() {
			rag.CloseSidecars()
			_ = coreclient.Default().Close()
			_ = os.RemoveAll(home)
		}, nil
	})
}
