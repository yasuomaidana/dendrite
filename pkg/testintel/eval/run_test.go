package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/coreclient/coretest"
	"Dendrite/pkg/llmchat"
	"Dendrite/pkg/rag"
	"Dendrite/pkg/rag/ragtest"
	"Dendrite/pkg/sidecar"
	"Dendrite/pkg/testintel/models"
	"Dendrite/pkg/testkit"
)

// oneStep is a valid Stage 1 answer whose step the stand-in sidecar binds to loginAs.
const oneStep = `{"steps":[{"keyword":"when","action":"log","target":{"kind":"ui","name":"in as admin"},"expected_assertion":""}]}`

// gatewayServer is a LiteLLM gateway on a local port: a model list, and chat answers by model and in order.
type gatewayServer struct {
	URL string
	// answers per model ("flash as judge" when it reranks); the last one repeats, and none means HTTP 500.
	answers map[string][]string
	// price is the cost header of every answer ("" sends none).
	price string
	asked map[string]int
}

func serveGateway(t *testing.T, answers map[string][]string) *gatewayServer {
	t.Helper()
	g := &gatewayServer{answers: answers, price: "0.001", asked: map[string]int{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/model/info", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, g.modelList()) })
	mux.HandleFunc("/v1/chat/completions", g.chat)
	mux.HandleFunc("/api/generate", func(_ http.ResponseWriter, r *http.Request) {
		var body struct{ Model string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		g.asked["unload "+body.Model]++
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	g.URL = srv.URL
	t.Setenv("LITELLM_PROXY_URL", g.URL)
	return g
}

func (g *gatewayServer) modelList() string {
	entry := `{"model_name":%q,"litellm_params":{"model":%q,"api_base":%q},"model_info":{"mode":"chat","input_cost_per_token":%s}}`
	return `{"data":[` + fmt.Sprintf(entry, "local-coder", "ollama/small", g.URL, "0") + "," +
		fmt.Sprintf(entry, "local-alias", "ollama/small", g.URL, "0") + "," +
		fmt.Sprintf(entry, "local-other", "ollama/other", g.URL, "0") + "," +
		fmt.Sprintf(entry, "flash", "gemini/flash", "", "1e-7") + "," + fmt.Sprintf(entry, "pro", "gemini/pro", "", "1e-6") + `]}`
}

func (g *gatewayServer) chat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Model    string
		Messages []struct{ Content string }
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if len(body.Messages) > 0 && body.Messages[0].Content == judgeSystem {
		body.Model += " as judge"
	}
	answers := g.answers[body.Model]
	g.asked[body.Model]++
	if len(answers) == 0 {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if g.price != "" {
		w.Header().Set("x-litellm-response-cost", g.price)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 5},
		"choices": []any{map[string]any{"message": map[string]string{"content": answers[min(g.asked[body.Model], len(answers))-1]}}}})
}

// chatWith is a model of the gateway with its own meter.
func (g *gatewayServer) chatWith(model string, paid bool, limit float64) Chat {
	return Chat{Model: model, Paid: paid, Gateway: llmchat.Client{URL: g.URL + "/v1/chat/completions"}, Meter: &Meter{Limit: limit}, Timeout: 5 * time.Second}
}

func symbol(s string) *string { return &s }

// goldRows are three steps the stand-in binds as labelled, one it binds although it should not, and one it misses.
func goldRows() []GoldRow {
	bound := func(step string) GoldRow {
		return GoldRow{Step: step, Lang: "go", Repo: "app", GoldSymbol: symbol("loginAs"), GoldFile: symbol("e2e/helpers/auth.ts"), SourceFile: "a_test.go"}
	}
	none := func(step string) GoldRow {
		return GoldRow{Step: step, Lang: "go", Repo: "app", SourceFile: "a_test.go"}
	}
	return []GoldRow{bound("log in as admin"), bound("log in twice"), none("open the page"), none("log the error"), bound("sign in")}
}

// lab is an evaluation on stand-in sidecars, with one repository of one helper.
func lab(t *testing.T) Config {
	t.Helper()
	coretest.UseStandin(t)
	ragtest.UseStandin(t, "1.17.0")
	repo := t.TempDir()
	testkit.WriteFile(t, filepath.Join(repo, "a_test.go"), "package a\nfunc newRig(t *testing.T) int { return 1 }\nfunc TestA(t *testing.T) {}\n", 0o644)
	core := coreclient.New(sidecar.DefaultLocator())
	t.Cleanup(func() { _ = core.Close() })
	return Config{Rows: goldRows(), Repos: map[string]string{"app": repo}, Rungs: AllRungs, State: t.TempDir(), Core: core, Progress: io.Discard,
		Pairs: []Pair{{ID: 1, A: "log in", B: "I log in", Label: 1}, {ID: 2, A: "log out", B: "open", Label: 0}, {ID: 3, A: "x", B: "y", Label: 0}}}
}

func rungOf(t *testing.T, r *Report, rung models.Rung) RungReport {
	t.Helper()
	rr := r.rung(rung)
	testkit.Equal(t, "reported rung", rr.Rung, rung)
	return rr
}

// TestRunMeasuresEveryRungAndResumes runs all three rungs, then again: the second run asks no model.
func TestRunMeasuresEveryRungAndResumes(t *testing.T) {
	cfg := lab(t)
	g := serveGateway(t, map[string][]string{"local-coder": {oneStep}, "flash": {oneStep}, "flash as judge": {`{"order":[1],"confidence":0.9}`}})
	paid := g.chatWith("flash", true, 1)
	cfg.Local, cfg.Paid, cfg.PaidSample = []Chat{g.chatWith("local-coder", false, 0)}, &paid, 5
	first := testkit.Build(t, func() (*Report, error) { return Run(context.Background(), cfg) })
	testkit.Equal(t, "rows", first.Rows, 5)
	testkit.Equal(t, "bound", first.Bound, 3)
	for _, rung := range AllRungs {
		rr := rungOf(t, first, rung)
		testkit.Equal(t, string(rung)+" status", rr.Status, Measured)
		testkit.Equal(t, string(rung)+" calibrated", rr.Threshold.Calibrated, true)
		testkit.Equal(t, string(rung)+" recall", f3(rr.Bind.R25), "0.667")
		testkit.Equal(t, string(rung)+" pairs", rr.Pairs.Pairs, 3)
		testkit.Equal(t, string(rung)+" pipeline rows", rr.Pipeline.Rows, 5)
		testkit.Equal(t, string(rung)+" JSON validity", f3(rr.Generators[0].Valid), "1.000")
	}
	local := rungOf(t, first, models.RungLocal)
	testkit.Equal(t, "local models", local.models(), "candle:standin, cross-encoder")
	testkit.Equal(t, "misses", *first.Misses, Misses{Bound: 3, NoSharedWord: 1, NotRecalled: 1})
	testkit.Equal(t, "recall rows", len(first.Recall), 2)
	testkit.Equal(t, "spent", f3(first.SpentUSD), "0.011")

	calls := func() int { return g.asked["flash"] + g.asked["flash as judge"] + g.asked["local-coder"] }
	asked := calls()
	paid.Meter = &Meter{Limit: 1}
	second := testkit.Build(t, func() (*Report, error) { return Run(context.Background(), cfg) })
	testkit.Equal(t, "calls after a resume", calls(), asked)
	testkit.Equal(t, "spent, remembered", f3(second.SpentUSD), "0.011")
}

// TestRunReportsWhatItCannotMeasure keeps every rung in the report, with the reason and the default cutoff.
func TestRunReportsWhatItCannotMeasure(t *testing.T) {
	cfg := lab(t)
	cfg.Rungs = []models.Rung{models.RungDegraded, models.RungGateway}
	r := testkit.Build(t, func() (*Report, error) { return Run(context.Background(), cfg) })
	testkit.Equal(t, "local", rungOf(t, r, models.RungLocal).Status, "not run (--rung)")
	testkit.Contains(t, rungOf(t, r, models.RungGateway).Status, "no paid gateway model")
	testkit.Equal(t, "default cutoff", f3(rungOf(t, r, models.RungGateway).Threshold.Reuse), "0.800")

	t.Setenv("STANDIN_NO_MODELS", "1")
	cfg.Rungs, cfg.State = AllRungs, t.TempDir()
	r = testkit.Build(t, func() (*Report, error) { return Run(context.Background(), cfg) })
	testkit.Contains(t, rungOf(t, r, models.RungLocal).Status, "unavailable: rung unavailable: the sidecar has no embedder")
	testkit.Equal(t, "degraded", rungOf(t, r, models.RungDegraded).Status, Measured)
}

// TestRunStopsPaidModelsAtTheLimit reports how far the gateway rung came: with 0.0025 the third call is the last one,
// among the pairs; with 0.0005 it is the first, among the gold rows.
func TestRunStopsPaidModelsAtTheLimit(t *testing.T) {
	cfg := lab(t)
	g := serveGateway(t, map[string][]string{"flash": {oneStep}, "flash as judge": {`{"order":[1],"confidence":0.9}`}})
	cfg.PaidSample, cfg.Rungs = 4, []models.Rung{models.RungGateway}
	run := func(limit float64) (RungReport, float64) {
		paid := g.chatWith("flash", true, limit)
		cfg.Paid, cfg.State = &paid, t.TempDir()
		r := testkit.Build(t, func() (*Report, error) { return Run(context.Background(), cfg) })
		return rungOf(t, r, models.RungGateway), r.SpentUSD
	}
	rr, spent := run(0.0025)
	testkit.Equal(t, "status", rr.Status, Measured)
	testkit.Contains(t, rr.Pairs.Stopped, "spending limit")
	testkit.Contains(t, rr.Generators[0].Stopped, "spending limit")
	testkit.Equal(t, "no steps, no pipeline", rr.Pipeline == nil, true)
	testkit.Equal(t, "spent", f3(spent), "0.003")
	rr, _ = run(0.0005)
	testkit.Contains(t, rr.Status, "measured, stopped after 2 of 4 rows")
	t.Setenv("STANDIN_FAIL", "test_rag.bind")
	rr, _ = run(1)
	testkit.Contains(t, rr.Status, "unavailable: test_rag.bind")
}

// TestRunNeverPaysWithoutASampleAndALimit asks no paid model unless both were chosen.
func TestRunNeverPaysWithoutASampleAndALimit(t *testing.T) {
	cfg := lab(t)
	g := serveGateway(t, map[string][]string{"flash": {oneStep}, "flash as judge": {`{"order":[1],"confidence":0.9}`}})
	cfg.Rungs = []models.Rung{models.RungGateway}
	for name, tc := range map[string]struct {
		sample int
		limit  float64
	}{"neither": {0, 0}, "no limit": {4, 0}, "no sample": {0, 1}, "negative": {-1, -1}} {
		paid := g.chatWith("flash", true, tc.limit)
		cfg.Paid, cfg.PaidSample, cfg.State = &paid, tc.sample, t.TempDir()
		r := testkit.Build(t, func() (*Report, error) { return Run(context.Background(), cfg) })
		rr := rungOf(t, r, models.RungGateway)
		testkit.Contains(t, rr.Status, "not run: paid models need --paid-sample and --max-usd")
		testkit.Equal(t, name+" calibrated", rr.Threshold.Calibrated, false)
		testkit.Equal(t, name+" calls", g.asked["flash"]+g.asked["flash as judge"], 0)
	}
}

// TestRunWithoutAUsableChatModel still measures binding, and says why there are no steps by a model.
func TestRunWithoutAUsableChatModel(t *testing.T) {
	cfg := lab(t)
	cfg.Rungs = []models.Rung{models.RungLocal}
	r := testkit.Build(t, func() (*Report, error) { return Run(context.Background(), cfg) })
	testkit.Contains(t, rungOf(t, r, models.RungLocal).Generators[0].Stopped, "no local chat model")

	chat := serveGateway(t, nil).chatWith("local-coder", false, 0)
	chat.Served.LiteLLMParams.Model, chat.Served.LiteLLMParams.APIBase = "ollama/small", "http://127.0.0.1:1"
	var progress strings.Builder
	cfg.Local, cfg.Progress = []Chat{chat}, &progress
	r = testkit.Build(t, func() (*Report, error) { return Run(context.Background(), cfg) })
	testkit.Contains(t, rungOf(t, r, models.RungLocal).Generators[0].Stopped, "500")
	testkit.Contains(t, progress.String(), "unloading small")
}

// TestWriteReportsProgress has more rows than one progress line covers.
func TestWriteReportsProgress(t *testing.T) {
	g := serveGateway(t, map[string][]string{"local-coder": {oneStep}})
	var progress strings.Builder
	r := &runner{cfg: Config{Progress: &progress}, journal: journalIn(t)}
	rows := make([]GoldRow, 20)
	for i := range rows {
		rows[i].Step = fmt.Sprintf("log in %d", i)
	}
	written, err := r.write(context.Background(), g.chatWith("local-coder", false, 0), rows)
	testkit.Check(t, err)
	testkit.Equal(t, "written", len(written), 20)
	testkit.Contains(t, progress.String(), "20 of 20")
}

func TestRunErrors(t *testing.T) {
	cfg := lab(t)
	run := func(change func(*Config)) error {
		c := cfg
		c.State = t.TempDir()
		change(&c)
		_, err := Run(context.Background(), c)
		return err
	}
	for want, change := range map[string]func(*Config){
		"not a directory":               func(c *Config) { c.State = filepath.Join(testkit.RegularFile(t), "x") },
		"pass --repo app=<path>":        func(c *Config) { c.Repos = nil },
		"has no test helpers":           func(c *Config) { c.Repos = map[string]string{"app": t.TempDir()} },
		"the degraded rung must answer": func(*Config) { t.Setenv("STANDIN_FAIL", "test_rag.bind") },
	} {
		if err := run(change); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
}

// TestRunKeepsWhatAStoppedStageMeasured has the reranker, then the retrievers, then the pipeline fail.
func TestRunKeepsWhatAStoppedStageMeasured(t *testing.T) {
	cfg := lab(t)
	j := journalIn(t)
	pool := newPool("app", nil)
	r := &runner{cfg: cfg, journal: j, sidecar: &Sidecar{Journal: j, Scratch: t.TempDir()}, pools: map[string]*Pool{"app": pool}, report: &Report{}}
	calls := 0
	failing := func(context.Context, *Pool, string) (Answer, error) {
		if calls++; calls > 1 {
			return Answer{}, io.ErrUnexpectedEOF
		}
		return Answer{}, nil
	}
	ms, err := r.bindAll(context.Background(), failing, cfg.Rows)
	testkit.Equal(t, "rows before the failure", len(ms), 1)
	testkit.Equal(t, "failure", err, io.ErrUnexpectedEOF)
	testkit.Equal(t, "reranker without a ranked answer", rerankerOf(ms), "")

	check := checkPairs(context.Background(), failing, cfg.Pairs, 0.5)
	testkit.Equal(t, "pairs", check, PairCheck{Stopped: "unexpected EOF"})

	var rr RungReport
	r.pipeline(context.Background(), plan{bind: failing, genRows: cfg.Rows}, &rr, []Generated{splitRules("log in")}, 0.5)
	testkit.Equal(t, "no pipeline score", rr.Pipeline == nil, true)

	t.Setenv("STANDIN_FAIL", "test_rag.bind")
	rag.CloseSidecars()
	r.retrievers(context.Background(), ms)
	testkit.Equal(t, "no retriever table", len(r.report.Recall), 0)
	_ = os.Unsetenv("STANDIN_FAIL")
}
