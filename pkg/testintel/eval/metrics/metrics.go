// Package metrics holds the pure measures of the Test Intelligence evaluation (DEN-957): ranking, REUSE/CREATE_NEW
// decisions, answer validity and the calibration of a REUSE cutoff.
package metrics

import (
	"math"
	"slices"

	"Dendrite/pkg/llmchat"
	"Dendrite/pkg/testintel/decompose"
)

// RecallAtK is the share of ranks within the first k. A rank counts from 1; 0 means the gold helper is absent.
func RecallAtK(ranks []int, k int) float64 {
	return meanOf(ranks, func(r int) float64 {
		if r >= 1 && r <= k {
			return 1
		}
		return 0
	})
}

// PrecisionAt1 is the share of steps whose first candidate is the gold helper.
func PrecisionAt1(ranks []int) float64 { return RecallAtK(ranks, 1) }

// MRRAtK is the mean of 1/rank, counting a rank beyond k as 0.
func MRRAtK(ranks []int, k int) float64 {
	return meanOf(ranks, func(r int) float64 {
		if r >= 1 && r <= k {
			return 1 / float64(r)
		}
		return 0
	})
}

// JSONValidity is the share of model answers that hold a steps object following step.schema.json.
func JSONValidity(answers []string) float64 {
	return meanOf(answers, func(a string) float64 {
		if validSteps(a) {
			return 1
		}
		return 0
	})
}

// validSteps reads an answer the way Stage 1 does: the JSON object in it, validated.
func validSteps(answer string) bool {
	obj, err := llmchat.JSON(answer, '{', '}')
	if err != nil {
		return false
	}
	_, err = decompose.Validate(obj)
	return err == nil
}

// Confusion counts REUSE (positive) and CREATE_NEW (negative) decisions against the labels.
type Confusion struct {
	TP int `json:"tp"`
	FP int `json:"fp"`
	FN int `json:"fn"`
	TN int `json:"tn"`
}

// ReuseF1 is the F1 of the REUSE class alone. On a gold set where most steps are bound, answering REUSE every
// time already scores high on it.
func (c Confusion) ReuseF1() float64 { return f1(c.TP, c.FP, c.FN) }

// MacroF1 is the mean F1 of the REUSE and CREATE_NEW classes; always answering the same thing scores at most 0.5.
func (c Confusion) MacroF1() float64 { return (f1(c.TP, c.FP, c.FN) + f1(c.TN, c.FN, c.FP)) / 2 }

func f1(tp, fp, fn int) float64 {
	if tp == 0 {
		return 0
	}
	return 2 * float64(tp) / float64(2*tp+fp+fn)
}

// Percentile is the nearest-rank p-th percentile (p from 0 to 1) of values, 0 when there are none.
func Percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := slices.Sorted(slices.Values(values))
	return sorted[max(int(math.Ceil(p*float64(len(sorted))))-1, 0)]
}

func meanOf[T any](items []T, score func(T) float64) float64 {
	if len(items) == 0 {
		return 0
	}
	sum := 0.0
	for _, it := range items {
		sum += score(it)
	}
	return sum / float64(len(items))
}
