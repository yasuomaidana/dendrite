package eval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"Dendrite/pkg/testintel/eval/metrics"
	"Dendrite/pkg/testintel/models"
	"Dendrite/pkg/testkit"
)

// sample has a measured local rung, a gateway rung stopped early and a degraded rung that was not run.
func sample() *Report {
	pairs := &PairCheck{Pairs: 3, Precision: 1, Recall: 0.5, F1: 0.667, Stopped: "the spending limit is reached"}
	return &Report{Rows: 4, Bound: 3, SpentUSD: 0.0123, Baseline: metrics.Confusion{TP: 3, FP: 1},
		Recall: []RecallRow{{Repo: "app", Helpers: 7, Bound: 3, BM25: 0.1, Dense: 0.2, Hybrid: 0.95, P1: 0.5}},
		Misses: &Misses{Bound: 3, NoSharedWord: 2, NotRecalled: 1, TooDeep: 0, Outranked: 1},
		Rungs: []RungReport{
			{Rung: models.RungDegraded, Status: "not run (--rung)", Threshold: Threshold{Reuse: 0.9}},
			{Rung: models.RungLocal, Status: Measured, Embedder: "jina", Reranker: "cross-encoder", Threshold: Threshold{Reuse: 0.42, Calibrated: true, Rows: 4},
				Bind:       BindScore{Rows: 4, R25: 0.95, P1: 0.5, MacroF1: 0.4, ReuseF1: 0.85, P50MS: 12},
				Generators: []GeneratorScore{{Model: "small", Rows: 4, Valid: 1, Usage: Usage{TokensIn: 10, TokensOut: 5}}}},
			{Rung: models.RungGateway, Status: "measured, stopped after 2 of 4 rows: x", Threshold: Threshold{Reuse: 0.6, Calibrated: true, Rows: 2},
				Pipeline: &BindScore{Rows: 2}, Pairs: pairs, Generators: []GeneratorScore{{Model: "flash", Stopped: "timeout"}}},
		}}
}

func TestReportWrite(t *testing.T) {
	dir := t.TempDir()
	testkit.WriteFile(t, filepath.Join(dir, NotesFile), "## Reasons\n\nBecause.\n", 0o644)
	testkit.Check(t, sample().Write(dir, []string{"Date: today"}))
	report := string(testkit.Build(t, func() ([]byte, error) { return os.ReadFile(filepath.Join(dir, ReportFile)) }))
	for _, want := range []string{"- Date: today", "at most about $0.0123",
		"| Hybrid Recall@25 | ≥ 0.90 | 0.950 | ✓ |", "| P@1 after rerank | ≥ 0.75 | 0.500 | ✗ missed |",
		"| F1, mean of REUSE and CREATE_NEW | ≥ 0.80 | 0.400 | ✗ missed |", "| F1 of REUSE alone | ≥ 0.80 | 0.850 | ✓ |",
		"REUSE scores F1 0.857", "| degraded | not run (--rung) |", "| local | jina, cross-encoder | 4 |", "| local | not measured |",
		"The gateway rung: measured, stopped after 2 of 4 rows: x.", "| local | small | 4 |", "| 10 / 5 | 0 | all rows |", "| timeout |",
		"| 0.90 | default, not calibrated", "3 (the spending limit is reached) | 1.000 | 0.500",
		"| app | 7 | 3 | 0.100 | 0.200 | 0.950 | 0.500 |", "Of 3 bound rows, 1 do not", "## Reasons\n\nBecause."} {
		testkit.Contains(t, report, want)
	}
	var thresholds map[models.Rung]Threshold
	raw := testkit.Build(t, func() ([]byte, error) { return os.ReadFile(filepath.Join(dir, ThresholdsFile)) })
	testkit.Check(t, json.Unmarshal(raw, &thresholds))
	testkit.Equal(t, "rungs", len(thresholds), 3)
	testkit.Equal(t, "local", thresholds[models.RungLocal], Threshold{Reuse: 0.42, Calibrated: true, Rows: 4})
}

// TestThresholdsAreMarkedNotForProduction holds what the command writes, and the committed file, to the mark.
func TestThresholdsAreMarkedNotForProduction(t *testing.T) {
	dir := t.TempDir()
	testkit.Check(t, sample().Write(dir, nil))
	for _, path := range []string{filepath.Join(dir, ThresholdsFile), "../../../docs/specs/test-intel/" + ThresholdsFile} {
		raw := testkit.Build(t, func() ([]byte, error) { return os.ReadFile(path) })
		var rungs map[models.Rung]map[string]any
		testkit.Check(t, json.Unmarshal(raw, &rungs))
		testkit.Equal(t, path+" rungs", len(rungs), len(AllRungs))
		for rung, fields := range rungs {
			testkit.Equal(t, path+" "+string(rung)+" production", fields["production"], any(false))
		}
	}
}

func TestReportWithoutTheLocalRung(t *testing.T) {
	r := &Report{}
	for _, target := range r.Targets() {
		testkit.Equal(t, target.Name, target.Met(), false)
	}
	text := r.Markdown(nil, "")
	testkit.Contains(t, text, "| not measured |")
	testkit.NotContains(t, text, "Recall@25 by retriever")
	testkit.NotContains(t, text, "Where the local rung")
}

func TestReportWriteErrors(t *testing.T) {
	if sample().Write(filepath.Join(t.TempDir(), "gone"), nil) == nil {
		t.Error("a missing directory must fail")
	}
	dir := t.TempDir()
	testkit.Check(t, os.Mkdir(filepath.Join(dir, NotesFile), 0o755))
	if sample().Write(dir, nil) == nil {
		t.Error("notes that cannot be read must fail")
	}
}
