package eval

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/rag"
	"Dendrite/pkg/testintel/bind"
	"Dendrite/pkg/testintel/eval/metrics"
	"Dendrite/pkg/testintel/models"
)

// AllRungs is the ladder in the order it is measured: the rung that needs no model first, so it is always there.
var AllRungs = []models.Rung{models.RungDegraded, models.RungLocal, models.RungGateway}

// Config is one evaluation.
type Config struct {
	Rows  []GoldRow
	Pairs []Pair
	// Repos maps a gold set repository to its checkout.
	Repos map[string]string
	// Rungs to measure; the others are listed as not run.
	Rungs []models.Rung
	// State keeps the journal and the scratch indexes between runs.
	State string
	// Samples cap the rows a stage measures: Sample the binding of free rungs and GenerateSample each local chat model
	// (0 for all), PaidSample every paid stage (0 asks no paid model).
	Sample, GenerateSample, PaidSample int
	// Local are the local chat models, the ladder's own choice first; Paid is the gateway's, when it serves one.
	Local []Chat
	Paid  *Chat
	Core  *coreclient.Client
	// Progress receives a line per stage.
	Progress io.Writer
}

// GeneratorScore is Stage 1 with one model.
type GeneratorScore struct {
	Model string `json:"model"`
	Rows  int    `json:"rows"`
	// FirstValid is the JSON validity of the first answers, Valid after the one repair.
	FirstValid float64 `json:"json_validity_first"`
	Valid      float64 `json:"json_validity"`
	P50MS      float64 `json:"p50_ms"`
	P95MS      float64 `json:"p95_ms"`
	Usage      Usage   `json:"usage"`
	Stopped    string  `json:"stopped,omitempty"`
}

// RungReport is everything measured on one rung.
type RungReport struct {
	Rung models.Rung `json:"rung"`
	// Status is "measured", or why it was not.
	Status   string    `json:"status"`
	Embedder string    `json:"embedder,omitempty"`
	Reranker string    `json:"reranker,omitempty"`
	Bind     BindScore `json:"bind"`
	// Pipeline binds the steps of the rung's first generator instead of the gold step itself.
	Pipeline   *BindScore       `json:"pipeline,omitempty"`
	Generators []GeneratorScore `json:"generators,omitempty"`
	Threshold  Threshold        `json:"threshold"`
	Pairs      *PairCheck       `json:"pairs,omitempty"`
}

// Measured is the status of a rung with results.
const Measured = "measured"

// Threshold is a rung's REUSE cutoff in thresholds.json.
type Threshold struct {
	Reuse float64 `json:"reuse"`
	// Calibrated is false when the rung could not be measured and Reuse is still the default.
	Calibrated bool `json:"calibrated"`
	Rows       int  `json:"rows"`
	// Production is always false: a cutoff is a measurement on this gold set, not a default to bind with. Those are
	// bind.DefaultThresholds, which a person changes.
	Production bool `json:"production"`
}

// Report is the outcome of an evaluation.
type Report struct {
	Rows     int               `json:"rows"`
	Bound    int               `json:"bound"`
	Pools    []*Pool           `json:"pools"`
	Rungs    []RungReport      `json:"rungs"`
	Recall   []RecallRow       `json:"recall_at_25,omitempty"`
	Misses   *Misses           `json:"local_misses,omitempty"`
	Baseline metrics.Confusion `json:"always_reuse_baseline"`
	SpentUSD float64           `json:"spent_usd"`
}

type runner struct {
	cfg     Config
	journal *Journal
	sidecar *Sidecar
	pools   map[string]*Pool
	rows    []GoldRow
	report  *Report
}

// Run measures every rung. The degraded rung must answer: without it there is nothing to fall back to, so its failure
// is an error. Another rung that cannot answer is reported with the reason.
func Run(ctx context.Context, cfg Config) (*Report, error) {
	journal, err := OpenJournal(filepath.Join(cfg.State, "journal.jsonl"))
	if err != nil {
		return nil, err
	}
	defer journal.Close()
	scratch := filepath.Join(cfg.State, "index")
	defer os.RemoveAll(scratch) // the journal keeps the answers; the indexes are cheap to rebuild
	defer rag.CloseSidecars()
	r := &runner{cfg: cfg, journal: journal, sidecar: &Sidecar{Journal: journal, Scratch: scratch},
		pools: map[string]*Pool{}, rows: firstOf(Spread(cfg.Rows), cfg.Sample), report: &Report{}}
	if err := r.loadPools(ctx); err != nil {
		return nil, err
	}
	for _, rung := range AllRungs {
		if !slices.Contains(cfg.Rungs, rung) {
			r.add(unmeasured(rung, "not run (--rung)"))
			continue
		}
		r.logf("rung %s", rung)
		if err := r.rung(ctx, rung); err != nil {
			return nil, err
		}
	}
	if cfg.Paid != nil {
		r.report.SpentUSD = cfg.Paid.Meter.Spent
	}
	return r.report, nil
}

func (r *runner) logf(format string, args ...any) { fmt.Fprintf(r.cfg.Progress, format+"\n", args...) }

func (r *runner) add(rr RungReport) { r.report.Rungs = append(r.report.Rungs, rr) }

func unmeasured(rung models.Rung, why string) RungReport {
	return RungReport{Rung: rung, Status: why, Threshold: Threshold{Reuse: bind.DefaultThresholds[rung]}}
}

func firstOf[T any](items []T, n int) []T {
	if n <= 0 || n > len(items) {
		return items
	}
	return items[:n]
}

// loadPools extracts the helpers of every repository the rows name.
func (r *runner) loadPools(ctx context.Context) error {
	langs := map[string][]string{}
	for _, row := range r.rows {
		if !slices.Contains(langs[row.Repo], row.Lang) {
			langs[row.Repo] = append(langs[row.Repo], row.Lang)
		}
		r.report.Rows++
		if row.GoldSymbol != nil {
			r.report.Bound++
		}
	}
	r.report.Baseline = metrics.Confusion{TP: r.report.Bound, FP: r.report.Rows - r.report.Bound}
	for _, repo := range sortedKeys(langs) {
		root := r.cfg.Repos[repo]
		if root == "" {
			return fmt.Errorf("no checkout of %s is known: pass --repo %s=<path>", repo, repo)
		}
		pool, err := LoadPool(ctx, r.cfg.Core, repo, root, langs[repo])
		if err != nil {
			return err
		}
		r.logf("%s: %d test helpers", repo, pool.Helpers)
		r.pools[repo] = pool
		r.report.Pools = append(r.report.Pools, pool)
	}
	return nil
}

// plan is what one rung runs: how it binds, which models write its steps, and how many rows it may measure.
type plan struct {
	rung       models.Rung
	bind       binder
	rows       []GoldRow
	pairs      []Pair
	generators []Chat
	genRows    []GoldRow
}

func (r *runner) planFor(rung models.Rung) (plan, string) {
	p := plan{rung: rung, rows: r.rows, pairs: Spread(r.cfg.Pairs), generators: r.cfg.Local, genRows: firstOf(r.rows, r.cfg.GenerateSample)}
	bm25 := func(ctx context.Context, pool *Pool, text string) (Answer, error) {
		return r.sidecar.Bind(ctx, bm25Arm, pool, text)
	}
	switch rung {
	case models.RungLocal:
		p.bind = func(ctx context.Context, pool *Pool, text string) (Answer, error) {
			return r.sidecar.Bind(ctx, localArm, pool, text)
		}
	case models.RungDegraded:
		p.bind, p.generators, p.genRows = bm25, nil, r.rows
	default:
		if r.cfg.Paid == nil {
			return p, "unavailable: no paid gateway model is served or allowed"
		}
		if r.cfg.PaidSample <= 0 || r.cfg.Paid.Meter.Limit <= 0 {
			return p, "not run: paid models need --paid-sample and --max-usd"
		}
		paid := *r.cfg.Paid
		p.bind = func(ctx context.Context, pool *Pool, text string) (Answer, error) {
			recalled, err := bm25(ctx, pool, text)
			if err != nil {
				return recalled, err
			}
			return paid.Judge(ctx, r.journal, pool, text, recalled)
		}
		p.rows, p.generators = firstOf(r.rows, r.cfg.PaidSample), []Chat{paid}
		p.genRows, p.pairs = p.rows, firstOf(p.pairs, r.cfg.PaidSample)
	}
	return p, ""
}

func (r *runner) rung(ctx context.Context, rung models.Rung) error {
	p, why := r.planFor(rung)
	if why != "" {
		r.add(unmeasured(rung, why))
		return nil
	}
	direct, err := r.bindAll(ctx, p.bind, p.rows)
	if err != nil && (rung == models.RungDegraded || ctx.Err() != nil) {
		return fmt.Errorf("the %s rung must answer: %w", rung, err)
	}
	if len(direct) == 0 {
		r.add(unmeasured(rung, "unavailable: "+err.Error()))
		return nil
	}
	rr := RungReport{Rung: rung, Status: Measured, Embedder: direct[0].answer.Embedder, Reranker: rerankerOf(direct)}
	if err != nil {
		rr.Status = fmt.Sprintf("%s, stopped after %d of %d rows: %v", Measured, len(direct), len(p.rows), err)
	}
	cutoff, _ := metrics.Sweep(scoredOf(direct))
	rr.Threshold = Threshold{Reuse: cutoff, Calibrated: true, Rows: len(direct)}
	rr.Bind = scoreOf(direct, cutoff)
	if len(p.pairs) > 0 {
		r.logf("  %d cukereuse pairs", len(p.pairs))
		check := checkPairs(ctx, p.bind, p.pairs, cutoff)
		rr.Pairs = &check
	}
	if rung == models.RungLocal {
		r.retrievers(ctx, direct)
	}
	r.stageOne(ctx, p, &rr, cutoff)
	r.add(rr)
	return ctx.Err()
}

// rerankerOf names the reranker of the first answer that needed one; a direct match does not say.
func rerankerOf(ms []measured) string {
	for _, m := range ms {
		if !m.answer.direct() && len(m.answer.Hits) > 0 {
			return m.answer.Reranker
		}
	}
	return ms[0].answer.Reranker
}

// bindAll binds the rows in order until one fails, and returns what it has.
func (r *runner) bindAll(ctx context.Context, b binder, rows []GoldRow) ([]measured, error) {
	var out []measured
	for _, row := range rows {
		a, err := b(ctx, r.pools[row.Repo], row.Step)
		if err != nil {
			return out, err
		}
		out = append(out, measured{row, a})
	}
	return out, nil
}

// retrievers compares BM25, the vectors alone and both, per repository, on the rows the local rung measured.
func (r *runner) retrievers(ctx context.Context, local []measured) {
	rows := make([]GoldRow, len(local))
	for i, m := range local {
		rows[i] = m.row
	}
	bind := func(a arm) binder {
		return func(ctx context.Context, pool *Pool, text string) (Answer, error) {
			return r.sidecar.Bind(ctx, a, pool, text)
		}
	}
	bm25, err := r.bindAll(ctx, bind(bm25Arm), rows)
	hybrid, err2 := r.bindAll(ctx, bind(hybridArm), rows)
	if err != nil || err2 != nil {
		r.logf("  no comparison of the retrievers: %v %v", err, err2)
		return
	}
	dense := make([]measured, len(rows))
	for i := range rows {
		dense[i] = measured{rows[i], denseOnly(hybrid[i].answer, bm25[i].answer)}
	}
	misses := missesOf(local, bm25)
	r.report.Misses = &misses
	recall := func(ms []measured) float64 { return metrics.RecallAtK(ranksOf(ms), recallK) }
	total := RecallRow{Repo: "all", Bound: misses.Bound, BM25: recall(bm25), Dense: recall(dense), Hybrid: recall(local), P1: metrics.PrecisionAt1(ranksOf(local))}
	for _, pool := range r.report.Pools {
		in := ofRepo(local, pool.Repo)
		total.Helpers += pool.Helpers
		r.report.Recall = append(r.report.Recall, RecallRow{Repo: pool.Repo, Helpers: pool.Helpers, Bound: len(ranksOf(in)),
			BM25: recall(ofRepo(bm25, pool.Repo)), Dense: recall(ofRepo(dense, pool.Repo)), Hybrid: recall(in), P1: metrics.PrecisionAt1(ranksOf(in))})
	}
	r.report.Recall = append(r.report.Recall, total)
}
