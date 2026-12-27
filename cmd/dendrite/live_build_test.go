//go:build penpotlive || playwrightlive

package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// buildDendrite builds the binary that users run.
func buildDendrite(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "dendrite")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return binary
}
