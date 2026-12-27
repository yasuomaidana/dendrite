package eval

import (
	"testing"

	"Dendrite/pkg/testkit"
)

// TestApplyOrder keeps every helper once: the judged ones first, the others in recall order.
func TestApplyOrder(t *testing.T) {
	hits := []Hit{hitNamed("a", 3), hitNamed("b", 2), hitNamed("c", 1)}
	for name, tc := range map[string]struct {
		content, order, by string
		confidence         float64
	}{
		"reordered":         {`{"order":[3,1],"confidence":0.7}`, "c a b", "judged", 0.7},
		"repeats and range": {`{"order":[2,2,0,9],"confidence":3}`, "b a c", "judged", 1},
		"prose":             {"the second one", "a b c", "unreadable", 0},
		"wrong types":       {`{"order":"b"}`, "a b c", "unreadable", 0},
	} {
		got, confidence, by := applyOrder(tc.content, hits)
		testkit.Equal(t, name+" order", names(got), tc.order)
		testkit.Equal(t, name+" by", by, tc.by)
		testkit.Equal(t, name+" confidence", confidence, tc.confidence)
	}
}
