package coreclient

import (
	"context"
	"testing"

	"Dendrite/pkg/testkit"
)

func TestExtractTests(t *testing.T) {
	source := "package a\n\nfunc newRig(t *testing.T) int { return 1 }\nfunc TestRig(t *testing.T) {}\n"
	chunks, err := testClient(t).ExtractTests(context.Background(), "go", "a/a_test.go", source)
	testkit.Check(t, err)
	testkit.Equal(t, "chunks", len(chunks), 2)
	testkit.Equal(t, "helper", chunks[0], TestChunk{Symbol: "newRig", Kind: "helper", Signature: "func newRig(t *testing.T) int",
		ImportPath: "a", File: "a/a_test.go", LineStart: 3, LineEnd: 3, Lang: "go", Namespace: "test_helpers"})
	testkit.Equal(t, "spec namespace", chunks[1].Namespace, "test_specs")
	if _, err := testClient(t).ExtractTests(context.Background(), "go", "b.go", "SYNTAX_ERROR"); err == nil {
		t.Error("a file the sidecar rejects must be an error")
	}
}
