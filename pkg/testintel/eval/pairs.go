package eval

import (
	"context"
	"io"

	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/testintel/eval/metrics"
)

// Pair is one labelled cukereuse pair: are the two Gherkin steps the same step?
type Pair struct {
	ID    int    `json:"id"`
	A     string `json:"text_a"`
	B     string `json:"text_b"`
	Label int    `json:"label"`
}

// ReadPairs decodes cukereuse-pairs.jsonl; the fields the check does not use are ignored.
func ReadPairs(r io.Reader) ([]Pair, error) { return readLines[Pair](r, "pair", false) }

// PairCheck is how a rung's cutoff does on the cukereuse pairs, data that had no part in choosing it.
type PairCheck struct {
	Pairs     int               `json:"pairs"`
	Confusion metrics.Confusion `json:"confusion"`
	Precision float64           `json:"precision"`
	Recall    float64           `json:"recall"`
	F1        float64           `json:"f1"`
	// Stopped says why fewer pairs than asked were measured.
	Stopped string `json:"stopped,omitempty"`
}

// checkPairs offers the binder one step definition, text_b, and asks it to bind text_a: a REUSE says the two are the
// same step.
func checkPairs(ctx context.Context, b binder, pairs []Pair, cutoff float64) PairCheck {
	var rows []metrics.Scored
	stopped := ""
	for _, p := range pairs {
		a, err := b(ctx, pairPool(p), p.A)
		if err != nil {
			stopped = err.Error()
			break
		}
		rows = append(rows, metrics.Scored{Confidence: a.Confidence, Bound: p.Label == 1, Candidate: len(a.Hits) > 0})
	}
	c := metrics.Decide(rows, cutoff)
	return PairCheck{Pairs: len(rows), Confusion: c, Precision: ratio(c.TP, c.TP+c.FP), Recall: ratio(c.TP, c.TP+c.FN), F1: c.ReuseF1(), Stopped: stopped}
}

func pairPool(p Pair) *Pool {
	return newPool("cukereuse", []coreclient.TestChunk{{Symbol: "step", Kind: "step_def", Signature: "Step(\"" + p.B + "\")",
		File: "steps.go", LineStart: 1, LineEnd: 1, Lang: "go", Namespace: "test_helpers"}})
}

func ratio(part, whole int) float64 {
	if whole == 0 {
		return 0
	}
	return float64(part) / float64(whole)
}
