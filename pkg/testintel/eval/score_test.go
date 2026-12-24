package eval

import (
	"testing"

	"Dendrite/pkg/testkit"
)

// at is a bound row whose gold helper is at rank (0: absent).
func at(rank int) measured {
	hits := make([]Hit, 12)
	if rank > 0 {
		hits[rank-1] = hitNamed("gold", 1)
	}
	return measured{GoldRow{GoldSymbol: symbol("gold"), GoldFile: symbol("h.go")}, Answer{Hits: hits, Confidence: 0.5}}
}

func TestMisses(t *testing.T) {
	local := []measured{at(1), at(2), at(11), at(0), {}}
	testkit.Equal(t, "misses", missesOf(local, []measured{at(0), at(3)}), Misses{Bound: 4, NoSharedWord: 1, NotRecalled: 1, TooDeep: 1, Outranked: 1})
}

func TestRightReuse(t *testing.T) {
	ms := []measured{at(1), at(2), {}}
	testkit.Equal(t, "half of the reused", rightReuse(ms, 0.5), 0.5)
	testkit.Equal(t, "nothing reused", rightReuse(ms, 0.6), 0.0)
}
