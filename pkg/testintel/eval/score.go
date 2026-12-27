package eval

import (
	"maps"
	"slices"

	"Dendrite/pkg/testintel/eval/metrics"
)

// folds is how many parts the held-out F1 splits the gold rows into.
const folds = 5

// measured is one gold row with the answer a binder gave it.
type measured struct {
	row    GoldRow
	answer Answer
}

func (m measured) bound() bool { return m.row.GoldSymbol != nil }

// rank is the gold helper's position; 0 when absent or when the row has none.
func (m measured) rank() int {
	if !m.bound() {
		return 0
	}
	return m.answer.Rank(*m.row.GoldSymbol, *m.row.GoldFile)
}

func ranksOf(ms []measured) []int {
	var ranks []int
	for _, m := range ms {
		if m.bound() {
			ranks = append(ranks, m.rank())
		}
	}
	return ranks
}

func scoredOf(ms []measured) []metrics.Scored {
	rows := make([]metrics.Scored, 0, len(ms))
	for _, m := range ms {
		rows = append(rows, metrics.Scored{Confidence: m.answer.Confidence, Bound: m.bound(), Candidate: len(m.answer.Hits) > 0})
	}
	return rows
}

// BindScore is the quality of one way of binding on the gold rows it measured.
type BindScore struct {
	Rows  int     `json:"rows"`
	Bound int     `json:"bound"`
	R25   float64 `json:"recall_at_25"`
	P1    float64 `json:"precision_at_1"`
	MRR5  float64 `json:"mrr_at_5"`
	// HeldOut are the decisions of 5-fold held-out cutoffs; the F1 target is judged on them.
	HeldOut metrics.Confusion `json:"held_out"`
	MacroF1 float64           `json:"macro_f1_held_out"`
	ReuseF1 float64           `json:"reuse_f1_held_out"`
	// RightReuse is the share of REUSE answers at the rung's cutoff that name the gold helper.
	RightReuse float64 `json:"right_reuse"`
	P50MS      float64 `json:"p50_ms"`
	P95MS      float64 `json:"p95_ms"`
	USD        float64 `json:"usd"`
}

func scoreOf(ms []measured, cutoff float64) BindScore {
	ranks, rows := ranksOf(ms), scoredOf(ms)
	held := metrics.HeldOut(rows, folds)
	s := BindScore{Rows: len(ms), Bound: len(ranks), R25: metrics.RecallAtK(ranks, recallK), P1: metrics.PrecisionAt1(ranks), MRR5: metrics.MRRAtK(ranks, 5),
		HeldOut: held, MacroF1: held.MacroF1(), ReuseF1: held.ReuseF1(), RightReuse: rightReuse(ms, cutoff)}
	var times []float64
	for _, m := range ms {
		times = append(times, m.answer.MS)
		s.USD += m.answer.USD
	}
	s.P50MS, s.P95MS = metrics.Percentile(times, 0.5), metrics.Percentile(times, 0.95)
	return s
}

// rightReuse is the share of REUSE answers at cutoff whose first candidate is the gold helper.
func rightReuse(ms []measured, cutoff float64) float64 {
	reused, right := 0, 0
	for _, m := range ms {
		if len(m.answer.Hits) == 0 || m.answer.Confidence < cutoff {
			continue
		}
		reused++
		if m.rank() == 1 {
			right++
		}
	}
	return ratio(right, reused)
}

// RecallRow is Recall@25 of each retriever for one repository ("all" for every one).
type RecallRow struct {
	Repo    string  `json:"repo"`
	Helpers int     `json:"helpers"`
	Bound   int     `json:"bound"`
	BM25    float64 `json:"bm25"`
	Dense   float64 `json:"dense"`
	Hybrid  float64 `json:"hybrid"`
	P1      float64 `json:"precision_at_1"`
}

// Misses says where the local rung loses the gold helper of a bound row.
type Misses struct {
	Bound int `json:"bound"`
	// NoSharedWord rows have no word in common with their gold helper's signature, doc and import path.
	NoSharedWord int `json:"no_shared_word"`
	// NotRecalled rows do not have it in the first 25; TooDeep have it behind the 10 the reranker reads; Outranked
	// have it among those 10, below another helper.
	NotRecalled int `json:"not_recalled"`
	TooDeep     int `json:"too_deep"`
	Outranked   int `json:"outranked"`
}

func missesOf(local, bm25 []measured) Misses {
	var out Misses
	for _, r := range ranksOf(local) {
		out.Bound++
		switch {
		case r == 0:
			out.NotRecalled++
		case r > judgeWindow:
			out.TooDeep++
		case r > 1:
			out.Outranked++
		}
	}
	for _, r := range ranksOf(bm25) {
		if r == 0 {
			out.NoSharedWord++
		}
	}
	return out
}

func ofRepo(ms []measured, repo string) []measured {
	var out []measured
	for _, m := range ms {
		if m.row.Repo == repo {
			out = append(out, m)
		}
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
