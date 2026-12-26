package eval

import (
	"os"
	"strings"
	"testing"

	"Dendrite/pkg/testkit"
)

func TestReadPairs(t *testing.T) {
	f := testkit.Build(t, func() (*os.File, error) { return os.Open("../../../docs/specs/test-intel/cukereuse-pairs.jsonl") })
	defer f.Close()
	pairs, err := ReadPairs(f)
	testkit.Check(t, err)
	testkit.Equal(t, "pairs", len(pairs), 1020)
	_, err = ReadPairs(strings.NewReader("no"))
	testkit.Contains(t, err.Error(), "pair line 1")
}
