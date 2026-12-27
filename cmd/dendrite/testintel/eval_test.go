package testintel

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/cmd/dendrite/internal/clitest"
	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/coreclient/coretest"
	"Dendrite/pkg/sidecar"
	"Dendrite/pkg/testintel/eval"
	"Dendrite/pkg/testintel/models"
	"Dendrite/pkg/testkit"

	"github.com/spf13/cobra"
)

var evalOutput = clitest.Output(func() *cobra.Command { return NewEvalCmd() })

// evalEnv is a repository "app" with one helper, a gold set of two rows and one pair, and stand-in sidecars. It
// returns the flags every run needs.
func evalEnv(t *testing.T) (args []string, dir string) {
	t.Helper()
	coretest.UseStandin(t) // both build with go, before planEnv empties PATH
	core := os.Getenv(sidecar.EnvVar(coreclient.BinaryName))
	planEnv(t, "")
	t.Setenv(sidecar.EnvVar(coreclient.BinaryName), core)
	dir = t.TempDir()
	repo := filepath.Join(dir, "app")
	testkit.WriteFile(t, filepath.Join(repo, "a_test.go"), "package a\nfunc newRig() int { return 1 }\n", 0o644)
	testkit.WriteFile(t, filepath.Join(dir, "gold.jsonl"),
		`{"step":"log in","lang":"go","repo":"app","gold_symbol":"loginAs","gold_file":"e2e/helpers/auth.ts","source_file":"a_test.go"}`+"\n"+
			`{"step":"open it","lang":"go","repo":"app","gold_symbol":null,"gold_file":null,"source_file":"a_test.go"}`+"\n", 0o644)
	testkit.WriteFile(t, filepath.Join(dir, "cukereuse-pairs.jsonl"), `{"id":1,"text_a":"log in","text_b":"I log in","label":1}`, 0o644)
	return []string{"eval", "--goldset", filepath.Join(dir, "gold.jsonl"), "--repo", "app=" + repo, "--offline"}, dir
}

// TestEvalText measures the free rungs without a gateway, names the skipped one and writes both files.
func TestEvalText(t *testing.T) {
	args, dir := evalEnv(t)
	out, code := evalOutput(t, args...)
	testkit.Equal(t, "exit", code, 0)
	testkit.Contains(t, squeeze(out), "no chat models:", "degraded measured; REUSE at or above 0.90", "local measured;",
		"gateway unavailable: no paid gateway model is served or allowed; REUSE at or above 0.80",
		"Hybrid Recall@25 (at least 0.90): 1.000, met: true", "wrote "+filepath.Join(dir, eval.ReportFile))
	report := string(testkit.Build(t, func() ([]byte, error) { return os.ReadFile(filepath.Join(dir, eval.ReportFile)) }))
	testkit.Contains(t, report, "Repository app at commit unknown", "| degraded | none, none | 2 |")
}

func TestEvalJSON(t *testing.T) {
	args, dir := evalEnv(t)
	t.Cleanup(func() { cli.Globals.JSON = false })
	var f evalFlags
	f.goldset, f.rungs, f.repos = filepath.Join(dir, "gold.jsonl"), []string{"degraded"}, map[string]string{"app": filepath.Join(dir, "app")}
	cli.Globals.JSON = true
	out := filepath.Join(dir, "out.json")
	file := testkit.Build(t, func() (*os.File, error) { return os.Create(out) })
	testkit.Check(t, runEval(context.Background(), file, io.Discard, f))
	testkit.Check(t, file.Close())
	var got evalResult
	testkit.Check(t, json.Unmarshal(testkit.Build(t, func() ([]byte, error) { return os.ReadFile(out) }), &got))
	testkit.Equal(t, "rungs", len(got.Rungs), len(eval.AllRungs))
	testkit.Equal(t, "an unmeasured target", got.Targets[0].Measured, false)
	cli.Globals.JSON = false
	text, code := evalOutput(t, append(args, "--rung", "degraded")...)
	testkit.Equal(t, "exit", code, 0)
	testkit.Contains(t, text, "Hybrid Recall@25 (at least 0.90): not measured")
}

// TestEvalAsksNoPaidModelByDefault serves a paid model and runs without the two flags that allow it, then with one.
func TestEvalAsksNoPaidModelByDefault(t *testing.T) {
	args, _ := evalEnv(t)
	paidCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/model/info" {
			paidCalls++
			return
		}
		fmt.Fprint(w, `{"data":[{"model_name":"flash","litellm_params":{"model":"gemini/flash"},"model_info":{"mode":"chat","input_cost_per_token":1e-7}}]}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("LITELLM_PROXY_URL", srv.URL)
	online := append(slices.DeleteFunc(args, func(a string) bool { return a == "--offline" }), "--rung", "gateway")
	for _, extra := range [][]string{nil, {"--paid-sample", "2"}, {"--max-usd", "1"}} {
		out, code := evalOutput(t, append(slices.Clone(online), extra...)...)
		testkit.Equal(t, "exit", code, 0)
		testkit.Contains(t, squeeze(out), "gateway not run: paid models need --paid-sample and --max-usd")
	}
	testkit.Equal(t, "paid calls", paidCalls, 0)
}

func TestEvalErrors(t *testing.T) {
	args, dir := evalEnv(t)
	clitest.UsageErrors(evalOutput)(t, [][]string{{"eval", "extra"}, append(args, "--rung", "cloud")})
	bad := filepath.Join(dir, "bad.jsonl")
	testkit.WriteFile(t, bad, "no", 0o644)
	for name, extra := range map[string][]string{
		"no gold set":      {"--goldset", filepath.Join(dir, "gone")},
		"unreadable pairs": {"--pairs", bad},
		"unknown checkout": {"--repo", "app="},
		"no report folder": {"--out", filepath.Join(dir, "gone")},
	} {
		if out, code := evalOutput(t, append(args, extra...)...); code == 0 {
			t.Errorf("%s: exit 0\n%s", name, out)
		}
	}
	t.Setenv("DENDRITE_HOME", "")
	t.Setenv("HOME", "")
	if _, code := evalOutput(t, args...); code == 0 {
		t.Error("no home and no --state must fail")
	}
}

// TestKnownRepos finds this project and its synapse peers, and what it can when something is missing.
func TestKnownRepos(t *testing.T) {
	t.Setenv("DENDRITE_HOME", t.TempDir())
	testkit.Equal(t, "outside a repository", len(knownRepos(t.TempDir())), 0)
	self, peer := t.TempDir(), t.TempDir()
	for _, dir := range []string{self, peer} {
		testkit.GitInit(t, dir, "main")
	}
	testkit.Equal(t, "without a project id", len(knownRepos(self)), 1)
	clitest.SaveRequestSynapse(t, "eco", []clitest.ReqMember{{Alias: "control", Dir: self}, {Alias: "rag-rs", Dir: peer}})
	repos := knownRepos(self)
	testkit.Equal(t, "repositories", len(repos), 2)
	testkit.Equal(t, "peer", filepath.Base(repos["rag-rs"]), filepath.Base(peer))
	testkit.Git(t, self, "commit", "--allow-empty", "-m", "x")
	testkit.Equal(t, "commit", commitOf(self), testkit.Git(t, self, "rev-parse", "--short", "HEAD"))
	t.Setenv("DENDRITE_HOME", "")
	t.Setenv("HOME", "")
	testkit.Equal(t, "without a home", len(knownRepos(self)), 1)
}

func TestParseRungs(t *testing.T) {
	rungs, err := parseRungs([]string{"local", "degraded"})
	testkit.Check(t, err)
	testkit.Equal(t, "rungs", len(rungs), 2)
	testkit.Equal(t, "first", rungs[0], models.RungLocal)
}
