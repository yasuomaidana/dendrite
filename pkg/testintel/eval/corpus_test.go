package eval

import (
	"context"
	"path/filepath"
	"testing"

	"Dendrite/pkg/testkit"
)

// TestLoadPool lists the helpers of a repository and never a spec.
func TestLoadPool(t *testing.T) {
	core := lab(t).Core
	root := t.TempDir()
	testkit.WriteFile(t, filepath.Join(root, "b/a_test.go"), "package a\nfunc newRig() int { return 1 }\nfunc TestA(t *testing.T) {}\n", 0o644)
	pool, err := LoadPool(context.Background(), core, "app", root, []string{"go", "ts"})
	testkit.Check(t, err)
	testkit.Equal(t, "helpers", pool.Helpers, 1)
	testkit.Equal(t, "file", pool.chunks[0].File, "b/a_test.go")
}

func TestLoadPoolErrors(t *testing.T) {
	core := lab(t).Core
	for name, root := range map[string]string{"a missing checkout": filepath.Join(t.TempDir(), "gone"), "no helpers": t.TempDir()} {
		if _, err := LoadPool(context.Background(), core, "app", root, []string{"go"}); err == nil {
			t.Errorf("%s must fail", name)
		}
	}
}
