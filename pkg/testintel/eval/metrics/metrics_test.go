package metrics

import (
	"math"
	"testing"

	"Dendrite/pkg/testkit"
)

// near fails unless got is want within rounding.
func near(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

// TestRankMetrics checks the metrics against values worked out by hand; rank 0 means the gold helper is absent.
func TestRankMetrics(t *testing.T) {
	for name, tc := range map[string]struct {
		ranks                    []int
		recall2, precision, mrr5 float64
	}{
		"no rows":           {nil, 0, 0, 0},
		"all first":         {[]int{1, 1}, 1, 1, 1},
		"none found":        {[]int{0, 0}, 0, 0, 0},
		"mixed":             {[]int{1, 2, 4, 0}, 0.5, 0.25, (1 + 0.5 + 0.25) / 4},
		"beyond the cutoff": {[]int{3, 6}, 0, 0, (1.0 / 3) / 2},
	} {
		near(t, name+" recall@2", RecallAtK(tc.ranks, 2), tc.recall2)
		near(t, name+" p@1", PrecisionAt1(tc.ranks), tc.precision)
		near(t, name+" mrr@5", MRRAtK(tc.ranks, 5), tc.mrr5)
	}
}

// TestF1 checks both F1 readings, and that answering REUSE every time looks good on one and bad on the other.
func TestF1(t *testing.T) {
	for name, tc := range map[string]struct {
		c            Confusion
		reuse, macro float64
	}{
		"empty":        {Confusion{}, 0, 0},
		"perfect":      {Confusion{TP: 3, TN: 1}, 1, 1},
		"always reuse": {Confusion{TP: 3, FP: 1}, 6.0 / 7, 3.0 / 7},
		"mixed":        {Confusion{TP: 2, FP: 1, FN: 1, TN: 2}, 2.0 / 3, 2.0 / 3},
	} {
		near(t, name+" reuse F1", tc.c.ReuseF1(), tc.reuse)
		near(t, name+" macro F1", tc.c.MacroF1(), tc.macro)
	}
}

func TestJSONValidity(t *testing.T) {
	valid := `{"steps":[{"keyword":"when","action":"open","target":{"kind":"ui","name":"the page"},"expected_assertion":""}]}`
	near(t, "no answers", JSONValidity(nil), 0)
	near(t, "half valid", JSONValidity([]string{valid, "Sure: " + valid, `{"steps":[]}`, "no"}), 0.5)
}

func TestPercentile(t *testing.T) {
	near(t, "no values", Percentile(nil, 0.5), 0)
	values := []float64{4, 1, 3, 2}
	near(t, "median", Percentile(values, 0.5), 2)
	near(t, "p95", Percentile(values, 0.95), 4)
	testkit.Equal(t, "the input keeps its order", values[0], 4.0)
}
