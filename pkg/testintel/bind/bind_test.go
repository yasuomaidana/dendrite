package bind

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Dendrite/pkg/rag/ragtest"
	"Dendrite/pkg/sidecar"
	"Dendrite/pkg/testintel/decompose"
	"Dendrite/pkg/testintel/models"
	"Dendrite/pkg/testkit"
)

func step(keyword, action, kind, name, assertion string) decompose.Step {
	return decompose.Step{Keyword: keyword, Action: action, Target: decompose.Target{Kind: kind, Name: name}, ExpectedAssertion: assertion}
}

var steps = []decompose.Step{
	step("given", "log", "ui", "in as admin", ""),
	step("then", "see", "ui", "the reports page", "the reports page is shown"),
}

// standin points the locator at the stand-in sidecar (protocol 1.17.0) and returns a log of its calls.
func standin(t *testing.T) string {
	t.Helper()
	ragtest.UseStandin(t, "1.17.0")
	log := filepath.Join(t.TempDir(), "calls.log")
	t.Setenv("STANDIN_LOG", log)
	t.Setenv("STANDIN_DEGRADED", "")
	return log
}

func calls(t *testing.T, log string) int {
	t.Helper()
	data, _ := os.ReadFile(log)
	return strings.Count(string(data), "test_rag.bind ")
}

func TestBindReusesAndCreates(t *testing.T) {
	standin(t)
	r := Bind(context.Background(), steps, Options{Root: t.TempDir(), Lang: "ts"})
	testkit.Equal(t, "rung", r.Rung, models.RungLocal)
	testkit.Equal(t, "first decision", r.Bindings[0].Decision, Reuse)
	testkit.Equal(t, "first helper", r.Bindings[0].Candidates[0].Symbol, "loginAs")
	testkit.Equal(t, "no suggestion for a reuse", r.Bindings[0].Suggestion == nil, true)
	testkit.Equal(t, "second decision", r.Bindings[1].Decision, CreateNew)
	testkit.Equal(t, "suggestion", *r.Bindings[1].Suggestion, Suggestion{Kind: "Playwright page object method", Name: "seeTheReportsPage", Path: "e2e/pages/seeTheReportsPage.ts"})
	testkit.Equal(t, "step text", r.Bindings[1].Step, "then see the reports page the reports page is shown")
}

func TestBindAppliesTheThresholdOfTheRungThatAnswered(t *testing.T) {
	standin(t)
	t.Setenv("STANDIN_DEGRADED", "1")
	r := Bind(context.Background(), steps[:1], Options{Root: t.TempDir(), Thresholds: Thresholds{models.RungDegraded: 0.95}})
	testkit.Equal(t, "rung", r.Rung, models.RungDegraded)
	testkit.Equal(t, "degraded", r.Degraded, true)
	testkit.Equal(t, "a 0.9 match under the degraded 0.95 cutoff", r.Bindings[0].Decision, CreateNew)
	testkit.Contains(t, r.Reason, "without vectors or without a reranker")
}

func TestBindWithoutASidecarCreatesEverythingAndSaysWhy(t *testing.T) {
	t.Setenv(sidecar.EnvVar("dendrite-rag"), filepath.Join(t.TempDir(), "missing"))
	r := Bind(context.Background(), steps, Options{Root: t.TempDir(), Lang: "rust"})
	testkit.Equal(t, "degraded", r.Degraded, true)
	testkit.Equal(t, "rung", r.Rung, models.RungDegraded)
	testkit.Contains(t, r.Reason, "no binding: ")
	for _, b := range r.Bindings {
		testkit.Equal(t, "decision", b.Decision, CreateNew)
	}
	testkit.Equal(t, "rust fixture", *r.Bindings[0].Suggestion, Suggestion{Kind: "rstest fixture", Name: "log_in_as_admin", Path: "tests/common/mod.rs"})
}

func TestBindRefusesATooOldSidecar(t *testing.T) {
	ragtest.UseStandin(t, "1.16.0")
	r := Bind(context.Background(), steps[:1], Options{Root: t.TempDir()})
	testkit.Contains(t, r.Reason, "needs 1.17")
}

func TestBindCachesUntilInvalidated(t *testing.T) {
	log := standin(t)
	root := t.TempDir()
	cache := &Cache{Dir: t.TempDir()}
	opts := Options{Root: root, Cache: cache}
	for i := 0; i < 2; i++ {
		r := Bind(context.Background(), steps, opts)
		testkit.Equal(t, "cached steps", r.Cached, i*2)
	}
	testkit.Equal(t, "sidecar calls after a cache hit", calls(t, log), 1)
	testkit.Check(t, cache.Invalidate(root))
	testkit.Check(t, cache.Invalidate(root)) // nothing left to remove
	Bind(context.Background(), steps, opts)
	testkit.Equal(t, "sidecar calls after invalidation", calls(t, log), 2)
}

func TestNilCacheCachesNothing(t *testing.T) {
	var c *Cache
	c.Put(".", "x", Binding{})
	_, ok := c.Get(".", "x")
	testkit.Equal(t, "hit", ok, false)
	testkit.Check(t, c.Invalidate("."))
}

func TestCacheInvalidateReportsAFailure(t *testing.T) {
	dir := t.TempDir()
	c := &Cache{Dir: dir}
	testkit.Check(t, os.MkdirAll(filepath.Join(c.file("."), "child"), 0o755)) // a directory where the file goes
	if c.Invalidate(".") == nil {
		t.Error("a cache file that cannot be removed must be reported")
	}
}

func TestNormalizedKeyMatchesTheSidecar(t *testing.T) {
	testkit.Table(t, map[string]string{
		"Given the user  LOGS in.": "the user logs in",
		"and clicks":               "clicks",
		"":                         "",
	}, normalizedKey)
}

func TestSuggestions(t *testing.T) {
	createNew := Binding{Decision: CreateNew}
	near := Binding{Decision: CreateNew, Candidates: []Candidate{{File: "pkg/auth/testkit/users.go"}}}
	tests := []struct {
		name string
		b    Binding
		s    decompose.Step
		lang string
		want Suggestion
	}{
		{"go", createNew, step("when", "create", "db", "an order!", ""), "golang", Suggestion{"Go t.Helper() function", "createAnOrder", "internal/testkit/testkit.go"}},
		{"go near a candidate", near, step("when", "create", "db", "a user", ""), "go", Suggestion{"Go t.Helper() function", "createAUser", "pkg/auth/testkit/testkit.go"}},
		{"ts http", createNew, step("when", "send", "http", "a GET request", ""), "", Suggestion{"Vitest helper", "sendAGetRequest", "tests/helpers/sendAGetRequest.ts"}},
		{"punctuation word", createNew, step("when", "click", "ui", "the - button", ""), "ts", Suggestion{"Playwright page object method", "clickTheButton", "e2e/pages/clickTheButton.ts"}},
		{"rs alias", createNew, step("given", "seed", "fixture", "--users", ""), "rs", Suggestion{"rstest fixture", "seed_users", "tests/common/mod.rs"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testkit.Equal(t, "suggestion", *suggestFor(tt.b, tt.s, tt.lang), tt.want)
		})
	}
}

func TestStepText(t *testing.T) {
	for in, want := range map[decompose.Step]string{
		step("when", "open", "ui", "  the   page ", ""):                            "when open the page",
		step("then", "see", "ui", "the reports page", "the reports page is shown"): "then see the reports page the reports page is shown",
		step("then", "see", "ui", "the reports page", "See  the reports page "):    "then see the reports page",
		step("then", "check", "http", "status", "status is 200"):                   "then check status status is 200",
	} {
		testkit.Equal(t, "text", StepText(in), want)
	}
}

func TestStepTextOfTheRuleSplitterHoldsItsWordsOnce(t *testing.T) {
	testkit.Table(t, map[string]string{
		"its background should be the primary colour": "then its background should be the primary colour",
		"The banner shows": "then the banner shows",
		"Then it works":    "then it works",
		"Then works":       "then works",
		// The splitter lowers the first word, and İ lowers to an i that does not fold back to it.
		"İstanbul shows the map": "then istanbul shows the map",
		"Then İyi":               "then İyi",
	}, func(in string) string { return StepText(decompose.Split(in)[0]) })
}
