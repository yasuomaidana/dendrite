package eval

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"Dendrite/pkg/testkit"
)

// sidecarIn is a Sidecar over the stand-in, keeping its files under dir.
func sidecarIn(t *testing.T, dir string) *Sidecar {
	t.Helper()
	lab(t)
	return &Sidecar{Journal: journalIn(t), Scratch: dir}
}

func journalIn(t *testing.T) *Journal {
	t.Helper()
	j := testkit.Build(t, func() (*Journal, error) { return OpenJournal(filepath.Join(t.TempDir(), "j.jsonl")) })
	t.Cleanup(func() { _ = j.Close() })
	return j
}

func TestBindFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		arm             arm
		env, value      string
		text, want      string
		unavailable     bool
		scratchIsBroken bool
	}{
		"no scratch directory": {arm: bm25Arm, text: "log in", want: "not a directory", scratchIsBroken: true},
		"index fails":          {arm: bm25Arm, env: "STANDIN_FAIL", value: "test_rag.index", text: "log in", want: "test_rag.index"},
		"bind fails":           {arm: bm25Arm, env: "STANDIN_FAIL", value: "test_rag.bind", text: "log in", want: "test_rag.bind"},
		"no result":            {arm: bm25Arm, text: "no answer", want: "answered 0 steps for 1"},
		"no embedder":          {arm: localArm, env: "STANDIN_NO_MODELS", value: "all", text: "log in", want: "no embedder", unavailable: true},
		"no reranker":          {arm: localArm, env: "STANDIN_NO_MODELS", value: "rerank", text: "log in", want: "no reranker", unavailable: true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.scratchIsBroken {
				dir = testkit.RegularFile(t)
			}
			s := sidecarIn(t, dir)
			if tc.env != "" {
				t.Setenv(tc.env, tc.value)
			}
			_, err := s.Bind(context.Background(), tc.arm, newPool("app", nil), tc.text)
			if err == nil || !strings.Contains(err.Error(), tc.want) || errors.Is(err, ErrUnavailable) != tc.unavailable {
				t.Errorf("err = %v, want %q, unavailable %t", err, tc.want, tc.unavailable)
			}
		})
	}
}

func hitNamed(symbol string, score float64) Hit {
	return Hit{Symbol: symbol, File: "h.go", Score: score}
}

func names(hits []Hit) string {
	var out []string
	for _, h := range hits {
		out = append(out, h.Symbol)
	}
	return strings.Join(out, " ")
}

// TestDenseOnly takes the BM25 part off the fused scores: b leads the fusion only through BM25.
func TestDenseOnly(t *testing.T) {
	bm25 := Answer{Hits: []Hit{hitNamed("b", 0.5), hitNamed("a", 0.1)}}
	hybrid := Answer{MatchedBy: "fused", Hits: []Hit{hitNamed("b", 0.6), hitNamed("a", 0.5), hitNamed("c", 0.3)}}
	testkit.Equal(t, "dense order", names(denseOnly(hybrid, bm25).Hits), "a c b")
	testkit.Equal(t, "the hybrid answer is untouched", names(hybrid.Hits), "b a c")
	exact := Answer{MatchedBy: "exact", Hits: []Hit{hitNamed("x", 1)}}
	testkit.Equal(t, "a direct match stays", names(denseOnly(exact, bm25).Hits), "x")
}
