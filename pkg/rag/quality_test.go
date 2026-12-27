package rag

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Dendrite/pkg/rag/ragtest"
	"Dendrite/pkg/sidecar"
)

func qualityProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	body := strings.Repeat("x := 1\n", 12)
	for name, text := range map[string]string{"a.go": body, "b.go": body, "c.go": "y := 2\n", "r.rs": "REPEATED_TEST\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestQualityRunsEachGateThroughTheSidecar(t *testing.T) {
	ragtest.UseStandin(t, "1.11.0")
	dir := qualityProject(t)
	r := NewRetriever()
	ctx := context.Background()

	var loc struct {
		Totals struct{ Files, Failures int }
		Files  []struct {
			Path       string
			Production int
			Status     string
		}
	}
	if err := r.Quality(ctx, dir, "quality.loc", map[string]interface{}{"max_production_lines": 10, "warn_at": 5}, &loc); err != nil {
		t.Fatal(err)
	}
	if loc.Totals.Failures != 2 || loc.Totals.Files != 4 || loc.Files[0].Path != "a.go" || loc.Files[0].Status != "fail" {
		t.Errorf("loc = %+v", loc)
	}

	var clones struct {
		Totals struct{ Groups int }
		Groups []struct{ Locations []struct{ Path string } }
	}
	if err := r.Quality(ctx, dir, "quality.clones", map[string]interface{}{"min_lines": 5}, &clones); err != nil {
		t.Fatal(err)
	}
	if clones.Totals.Groups != 1 || len(clones.Groups[0].Locations) != 2 {
		t.Errorf("clones = %+v", clones)
	}

	var rst struct {
		Files      int
		Violations []struct{ Kind string }
	}
	if err := r.Quality(ctx, dir, "quality.rstest", nil, &rst); err != nil {
		t.Fatal(err)
	}
	if rst.Files != 1 || len(rst.Violations) != 1 || rst.Violations[0].Kind != "repeated_test" {
		t.Errorf("rstest = %+v", rst)
	}
}

func TestQualityRefusesWhatItCannotRunAndSaysHowToFixIt(t *testing.T) {
	ctx := context.Background()
	dir := qualityProject(t)
	if err := NewRetriever().Quality(ctx, dir, "quality.nope", nil, nil); err == nil || !strings.Contains(err.Error(), "unknown quality method") {
		t.Errorf("unknown method: %v", err)
	}
	if err := NewRetriever().Quality(ctx, filepath.Join(dir, "missing"), "quality.loc", nil, nil); err == nil {
		t.Error("a root that does not exist")
	}
	if err := NewRetriever().Quality(ctx, "", "quality.nope", nil, nil); err == nil {
		t.Error("an empty root is the current directory, and the method is still unknown")
	}

	ragtest.UseStandin(t, "1.10.0")
	err := NewRetriever().Quality(ctx, dir, "quality.clones", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "needs 1.11") || !strings.Contains(err.Error(), InstallHint) {
		t.Errorf("a sidecar that predates the method: %v", err)
	}
	var loc struct{ Totals struct{ Files int } }
	if err := NewRetriever().Quality(ctx, dir, "quality.loc", nil, &loc); err != nil || loc.Totals.Files != 4 {
		t.Errorf("1.10 serves quality.loc: %+v, %v", loc, err)
	}

	t.Setenv(sidecar.EnvVar("dendrite-rag"), filepath.Join(dir, "no-such-binary"))
	if err := NewRetriever().Quality(ctx, dir, "quality.loc", nil, nil); err == nil || !strings.Contains(err.Error(), "dendrite-rag") {
		t.Errorf("no sidecar: %v", err)
	}
}

func TestTestRAGIndexesAndBindsThroughTheSidecar(t *testing.T) {
	ragtest.UseStandin(t, "1.17.0")
	r, ctx, dir := NewRetriever(), context.Background(), t.TempDir()
	var index struct{ Namespaces map[string]int }
	if err := r.TestRAG(ctx, dir, "test_rag.index", map[string]interface{}{"chunks": []map[string]string{{"symbol": "loginAs"}}}, &index); err != nil {
		t.Fatal(err)
	}
	if index.Namespaces["test_helpers"] != 1 {
		t.Errorf("index = %+v", index)
	}
	var bind struct{ Results []struct{ Decision string } }
	params := map[string]interface{}{"steps": []map[string]string{{"id": "s1", "text": "log in"}}, "thresholds": map[string]float64{"reuse": 0.8}}
	if err := r.TestRAG(ctx, dir, "test_rag.bind", params, &bind); err != nil {
		t.Fatal(err)
	}
	if len(bind.Results) != 1 || bind.Results[0].Decision != "REUSE" {
		t.Errorf("bind = %+v", bind)
	}
}

func TestTestRAGRefusesOtherFamiliesAndOldSidecars(t *testing.T) {
	ragtest.UseStandin(t, "1.16.0")
	r, ctx, dir := NewRetriever(), context.Background(), t.TempDir()
	if err := r.TestRAG(ctx, dir, "quality.loc", nil, nil); err == nil || !strings.Contains(err.Error(), `unknown test_rag method "quality.loc"`) {
		t.Errorf("a quality method through TestRAG: %v", err)
	}
	if err := r.Quality(ctx, dir, "test_rag.bind", nil, nil); err == nil || !strings.Contains(err.Error(), `unknown quality method "test_rag.bind"`) {
		t.Errorf("a test_rag method through Quality: %v", err)
	}
	if err := r.TestRAG(ctx, dir, "test_rag.bind", nil, nil); err == nil || !strings.Contains(err.Error(), "needs 1.17") {
		t.Errorf("a 1.16 sidecar: %v", err)
	}
}
