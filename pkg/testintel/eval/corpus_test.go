package eval

import (
	"context"
	"path/filepath"
	"testing"

	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/sidecar"
	"Dendrite/pkg/testkit"
)

// TestLoadPool reads the helpers of the asked languages only, skips build output and files the extractor refuses, and
// never lists a spec.
func TestLoadPool(t *testing.T) {
	core := lab(t).Core
	root := t.TempDir()
	helper := "package a\nfunc newRig() int { return 1 }\nfunc TestA(t *testing.T) {}\n"
	for file, source := range map[string]string{"b/a_test.go": helper, "target/x_test.go": helper, "broken.go": "SYNTAX_ERROR",
		"c.py": helper, "types.d.ts": helper} {
		testkit.WriteFile(t, filepath.Join(root, file), source, 0o644)
	}
	pool, err := LoadPool(context.Background(), core, "app", root, []string{"go", "ts"})
	testkit.Check(t, err)
	testkit.Equal(t, "helpers", pool.Helpers, 1)
	testkit.Equal(t, "file", pool.chunks[0].File, "b/a_test.go")
}

func TestLoadPoolErrors(t *testing.T) {
	core := lab(t).Core
	if _, err := LoadPool(context.Background(), core, "app", filepath.Join(t.TempDir(), "gone"), []string{"go"}); err == nil {
		t.Error("a missing checkout must fail")
	}
	if _, err := fileHelpers(context.Background(), core, "go", filepath.Join(t.TempDir(), "gone.go"), "gone.go"); err == nil {
		t.Error("a file that cannot be read must fail")
	}
	missing := coreclient.New(sidecar.Locator{})
	defer missing.Close()
	t.Setenv(sidecar.EnvVar(coreclient.BinaryName), "")
	t.Setenv("PATH", t.TempDir())
	if _, err := fileHelpers(context.Background(), missing, "go", testkit.RegularFile(t), "a.go"); err == nil {
		t.Error("a missing extractor must fail")
	}
}
