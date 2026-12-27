package metrics

// Scored is one gold row after binding: how sure the binder was of its first candidate, and whether the label says
// a helper should be reused.
type Scored struct {
	Confidence float64
	// Bound is the label: true when the gold row names a helper.
	Bound bool
	// Candidate is false when the binder found nothing, which is CREATE_NEW at any cutoff.
	Candidate bool
}

// Decide counts the decisions the binder takes at a cutoff.
func Decide(rows []Scored, cutoff float64) Confusion {
	var c Confusion
	for _, r := range rows {
		reuse := r.Candidate && r.Confidence >= cutoff
		switch {
		case reuse && r.Bound:
			c.TP++
		case reuse:
			c.FP++
		case r.Bound:
			c.FN++
		default:
			c.TN++
		}
	}
	return c
}

// Sweep tries every cutoff from 0.00 to 1.00 by 0.01 and returns the one with the best macro F1. A tie takes the
// higher cutoff, so CREATE_NEW wins over a wrong REUSE.
func Sweep(rows []Scored) (float64, Confusion) {
	best, at := Decide(rows, 0), 0.0
	for i := 1; i <= 100; i++ {
		cutoff := float64(i) / 100
		if c := Decide(rows, cutoff); c.MacroF1() >= best.MacroF1() {
			best, at = c, cutoff
		}
	}
	return at, best
}

// HeldOut splits rows into folds and decides each fold at the cutoff swept on the others, so no row is judged by a
// cutoff it helped to choose.
func HeldOut(rows []Scored, folds int) Confusion {
	var total Confusion
	for f := range folds {
		var train, test []Scored
		for i, r := range rows {
			if i%folds == f {
				test = append(test, r)
			} else {
				train = append(train, r)
			}
		}
		cutoff, _ := Sweep(train)
		c := Decide(test, cutoff)
		total.TP, total.FP, total.FN, total.TN = total.TP+c.TP, total.FP+c.FP, total.FN+c.FN, total.TN+c.TN
	}
	return total
}
