package eval

import (
	"context"

	"Dendrite/pkg/rag"
	"Dendrite/pkg/testintel/eval/metrics"
	"Dendrite/pkg/testintel/models"
)

// stageOne measures the rung's step writers and binds the steps of the first one that answered. The degraded rung has
// no model: its rules write the steps.
func (r *runner) stageOne(ctx context.Context, p plan, rr *RungReport, cutoff float64) {
	if p.rung == models.RungDegraded {
		var written []Generated
		for _, row := range p.genRows {
			written = append(written, splitRules(row.Step))
		}
		rr.Generators = []GeneratorScore{generatorScore("rule-splitter", written, nil)}
		r.pipeline(ctx, p, rr, written, cutoff)
		return
	}
	if len(p.generators) == 0 {
		rr.Generators = []GeneratorScore{{Model: "none", Stopped: "no local chat model is served"}}
		return
	}
	var first []Generated
	for _, chat := range p.generators {
		r.logf("  steps by %s", chat.Model)
		rag.CloseSidecars() // the embedder and the reranker leave the memory to the chat model
		r.sidecar.current = ""
		written, err := r.write(ctx, chat, p.genRows)
		rr.Generators = append(rr.Generators, generatorScore(chat.Model, written, err))
		if len(first) == 0 {
			first = written
		}
		if err := chat.Unload(ctx); err != nil {
			r.logf("  %v", err)
		}
	}
	r.pipeline(ctx, p, rr, first, cutoff)
}

// write asks chat for the steps of every row until a call brings no answer.
func (r *runner) write(ctx context.Context, chat Chat, rows []GoldRow) ([]Generated, error) {
	var out []Generated
	for i, row := range rows {
		g, err := chat.Decompose(ctx, r.journal, row.Step)
		if err != nil {
			return out, err
		}
		out = append(out, g)
		if (i+1)%20 == 0 {
			r.logf("    %d of %d", i+1, len(rows))
		}
	}
	return out, nil
}

// pipeline scores both stages together on the rows that have steps.
func (r *runner) pipeline(ctx context.Context, p plan, rr *RungReport, written []Generated, cutoff float64) {
	var ms []measured
	for i, g := range written {
		a, err := pipeline(ctx, p.bind, r.pools[p.genRows[i].Repo], g)
		if err != nil {
			r.logf("  the pipeline stopped after %d rows: %v", len(ms), err)
			break
		}
		ms = append(ms, measured{p.genRows[i], a})
	}
	if len(ms) > 0 {
		s := scoreOf(ms, cutoff)
		rr.Pipeline = &s
	}
}

func generatorScore(model string, written []Generated, stopped error) GeneratorScore {
	s := GeneratorScore{Model: model, Rows: len(written)}
	var first []string
	var times []float64
	valid := 0
	for _, g := range written {
		first = append(first, g.Answers[0])
		times = append(times, g.Usage.MS)
		if len(g.Steps) > 0 {
			valid++
		}
		s.Usage.Calls += g.Usage.Calls
		s.Usage.TokensIn += g.Usage.TokensIn
		s.Usage.TokensOut += g.Usage.TokensOut
		s.Usage.USD += g.Usage.USD
		s.Usage.MS += g.Usage.MS
	}
	s.FirstValid, s.Valid = metrics.JSONValidity(first), ratio(valid, len(written))
	s.P50MS, s.P95MS = metrics.Percentile(times, 0.5), metrics.Percentile(times, 0.95)
	if stopped != nil {
		s.Stopped = stopped.Error()
	}
	return s
}
