package testintel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/cmd/dendrite/internal/clitest"
	"Dendrite/pkg/testintel/run"
	"Dendrite/pkg/testkit"

	"github.com/spf13/cobra"
)

var runOutput = clitest.Output(func() *cobra.Command { return NewRunCmd() })

const playwrightReport = `{"stats":{"expected":2,"unexpected":0,"flaky":0,"skipped":0,"duration":2500},"suites":[]}`

// tools puts npx and k6 scripts first on PATH. npx answers playwright with report and har-to-k6 with a
// script; k6 exports summary and exits with code.
func tools(t *testing.T, report, summary, code string) {
	t.Helper()
	bin := t.TempDir()
	testkit.WriteFile(t, filepath.Join(bin, "npx"), `#!/bin/sh
if [ "$1" = "playwright" ]; then cat <<'EOF'
`+report+`
EOF
exit 0; fi
echo 'export default function () {}' > "$5"
`, 0o755)
	testkit.WriteFile(t, filepath.Join(bin, "k6"), "#!/bin/sh\necho '"+summary+"' > \"$4\"\nexit "+code+"\n", 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// countingGateway counts every request a LiteLLM gateway would get.
func countingGateway(t *testing.T) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { n.Add(1) }))
	t.Cleanup(srv.Close)
	t.Setenv("LITELLM_PROXY_URL", srv.URL)
	return &n
}

func TestRunE2EWritesTheResultAndCallsNoModel(t *testing.T) {
	gateway := countingGateway(t)
	tools(t, playwrightReport, "", "0")
	dir := t.TempDir()
	out, code := runOutput(t, "run", "--e2e", "--dir", dir, "login.spec.ts")
	testkit.Equal(t, "exit", code, 0)
	testkit.Contains(t, out, "2 passed, 0 failed, 0 flaky, 0 skipped in 2.5s")
	var r run.E2EResult
	data, err := os.ReadFile(filepath.Join(dir, "test-results", "dendrite-e2e.json"))
	testkit.Check(t, err)
	testkit.Check(t, json.Unmarshal(data, &r))
	testkit.Equal(t, "ok", r.OK, true)
	testkit.Equal(t, "gateway requests", gateway.Load(), int32(0))
}

func TestRunE2EFailuresFailTheCommand(t *testing.T) {
	tools(t, `{"stats":{"expected":0,"unexpected":1},"suites":[{"title":"a.spec.ts","specs":[{"title":"x","ok":false}]}]}`, "", "0")
	out, code := runOutput(t, "run", "--e2e", "--dir", t.TempDir())
	testkit.Contains(t, out, "- a.spec.ts › x", "1 end-to-end test(s) failed")
	if code == 0 {
		t.Error("a failing spec must fail the command")
	}
}

func TestRunLoad(t *testing.T) {
	tests := []struct {
		name, summary, code string
		ok                  bool
		want                string
	}{
		{"holds", `{"metrics":{"http_req_duration":{"thresholds":{"p(95)<500":false}}}}`, "0", true, "✓ http_req_duration p(95)<500"},
		{"fails", `{"metrics":{"http_req_duration":{"thresholds":{"p(95)<500":true}}}}`, "99", false, "a load threshold did not hold"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tools(t, "", tt.summary, tt.code)
			out, code := runOutput(t, "run", "--load", "--from-har", "e2e.har", "--dir", t.TempDir(), "--threshold", "http_req_duration=p(95)<500")
			testkit.Contains(t, out, tt.want)
			testkit.Equal(t, "ok", code == 0, tt.ok)
		})
	}
}

func TestRunJSON(t *testing.T) {
	t.Cleanup(func() { cli.Globals.JSON = false })
	tools(t, playwrightReport, `{"metrics":{}}`, "0")
	out, code := runOutput(t, "run", "--e2e", "--json", "--dir", t.TempDir())
	testkit.Equal(t, "e2e exit", code, 0)
	testkit.Contains(t, out, `"passed": 2`)
	out, code = runOutput(t, "run", "--load", "--json", "--from-har", "x.har", "--dir", t.TempDir())
	testkit.Equal(t, "load exit", code, 0)
	testkit.Contains(t, out, `"ok": true`)
}

func TestRunJSONStillFailsTheCommand(t *testing.T) {
	t.Cleanup(func() { cli.Globals.JSON = false })
	tools(t, `{"stats":{"expected":0,"unexpected":1},"suites":[]}`, `{"metrics":{"m":{"thresholds":{"p(95)<500":true}}}}`, "99")
	for _, args := range [][]string{
		{"run", "--e2e", "--json", "--dir", t.TempDir()},
		{"run", "--load", "--json", "--from-har", "x.har", "--dir", t.TempDir()},
	} {
		out, code := runOutput(t, args...)
		testkit.Contains(t, out, `"ok": false`)
		if code == 0 {
			t.Errorf("%v must fail under --json too", args)
		}
	}
}

func TestRunErrors(t *testing.T) {
	clitest.UsageErrors(runOutput)(t, [][]string{
		{"run"}, {"run", "--e2e", "--load"}, {"run", "--load"},
		{"run", "--load", "--from-har", "x.har", "--threshold", "nometric"},
	})
	t.Setenv("PATH", t.TempDir())
	for _, args := range [][]string{{"run", "--e2e", "--dir", t.TempDir()}, {"run", "--load", "--from-har", "x.har", "--dir", t.TempDir()}} {
		if _, code := runOutput(t, args...); code == 0 {
			t.Errorf("%v without the tools must fail", args)
		}
	}
}

func TestRunE2EReportsAResultThatCannotBeWritten(t *testing.T) {
	tools(t, playwrightReport, "", "0")
	underFile := t.TempDir()
	testkit.WriteFile(t, filepath.Join(underFile, "file"), "", 0o644)
	isDir := t.TempDir()
	testkit.Check(t, os.MkdirAll(filepath.Join(isDir, "r.json"), 0o755))
	for _, args := range [][]string{
		{"run", "--e2e", "--dir", underFile, "--out", "file/r.json"},
		{"run", "--e2e", "--dir", isDir, "--out", "r.json"},
	} {
		if _, code := runOutput(t, args...); code == 0 {
			t.Errorf("%v must fail", args)
		}
	}
}
