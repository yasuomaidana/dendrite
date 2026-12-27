package metrics

import (
	"testing"

	"Dendrite/pkg/testkit"
)

func scored(bound bool, confidences ...float64) []Scored {
	var out []Scored
	for _, c := range confidences {
		out = append(out, Scored{Confidence: c, Bound: bound, Candidate: true})
	}
	return out
}

func TestDecideCountsEachOutcome(t *testing.T) {
	rows := append(scored(true, 0.9, 0.2), scored(false, 0.8, 0.1)...)
	rows = append(rows, Scored{Bound: true}, Scored{}) // no candidate: CREATE_NEW even at cutoff 0
	testkit.Equal(t, "cutoff 0.5", Decide(rows, 0.5), Confusion{TP: 1, FN: 2, FP: 1, TN: 2})
	testkit.Equal(t, "cutoff 0", Decide(rows, 0), Confusion{TP: 2, FN: 1, FP: 2, TN: 1})
}

// TestSweep separates the classes between 0.3 and 0.7: every cutoff in (0.3, 0.7] is perfect and the highest wins.
func TestSweep(t *testing.T) {
	cutoff, best := Sweep(append(scored(true, 0.7, 0.9), scored(false, 0.3, 0.1)...))
	near(t, "ties take the higher cutoff", cutoff, 0.7)
	testkit.Equal(t, "decisions", best, Confusion{TP: 2, TN: 2})
	cutoff, _ = Sweep(nil)
	near(t, "no rows means the strictest cutoff", cutoff, 1)
}

// TestHeldOut judges each fold with the cutoff of the others, so one odd row cannot pick its own cutoff.
func TestHeldOut(t *testing.T) {
	separable := append(scored(true, 0.8, 0.8, 0.8, 0.8, 0.8), scored(false, 0.2, 0.2, 0.2, 0.2, 0.2)...)
	testkit.Equal(t, "separable", HeldOut(separable, 5), Confusion{TP: 5, TN: 5})
	odd := append(scored(true, 0.8, 0.8, 0.8, 0.8, 0.1), scored(false, 0.2, 0.2, 0.2, 0.2, 0.2)...)
	testkit.Equal(t, "the odd row is missed", HeldOut(odd, 5), Confusion{TP: 4, FN: 1, TN: 5})
}
