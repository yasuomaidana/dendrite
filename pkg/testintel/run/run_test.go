package run

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Dendrite/pkg/npmlauncher"
	"Dendrite/pkg/npmlauncher/launchertest"
	"Dendrite/pkg/testkit"
)

// report is a Playwright JSON report: one pass, one failure nested in a describe block.
const report = `{"stats":{"expected":1,"unexpected":1,"flaky":0,"skipped":2,"duration":1234.5},
"suites":[{"title":"login.spec.ts","specs":[{"title":"logs in","ok":true}],
"suites":[{"title":"admin","specs":[{"title":"sees reports","ok":false}]}]}]}`

// tool writes an executable shell script named name into dir and returns its path.
func tool(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	testkit.WriteFile(t, p, "#!/bin/sh\n"+body+"\n", 0o755)
	return p
}

// launchers puts a script with body on PATH as bunx and npx; its arguments start with the package under both.
func launchers(t *testing.T, body string) {
	t.Helper()
	launchertest.Install(t, "#!/bin/sh\n[ \"$1\" != -y ] || shift\n"+body+"\n")
}

func TestRunE2EReadsThePlaywrightReport(t *testing.T) {
	dir := t.TempDir()
	args := filepath.Join(dir, "args")
	launchers(t, `echo "$@" > `+args+`; pwd >> `+args+`; cat <<'EOF'
`+report+`
EOF
exit 1`)
	r, err := RunE2E(context.Background(), E2EOptions{Dir: dir, Specs: []string{"login.spec.ts"}, Trace: true})
	testkit.Check(t, err)
	testkit.Equal(t, "result", strings.Join(r.Failures, ","), "login.spec.ts › admin › sees reports")
	testkit.Equal(t, "counts", [5]float64{float64(r.Passed), float64(r.Failed), float64(r.Flaky), float64(r.Skipped), r.DurationMS}, [5]float64{1, 1, 0, 2, 1234.5})
	testkit.Equal(t, "ok", r.OK, false)
	got, _ := os.ReadFile(args)
	testkit.Contains(t, string(got), "playwright test --reporter=json login.spec.ts --trace on", dir)
}

func TestRunE2EWithoutAReportIsAnError(t *testing.T) {
	launchers(t, `echo "Error: no tests found" >&2; exit 1`)
	_, err := RunE2E(context.Background(), E2EOptions{Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "no tests found") {
		t.Errorf("err = %v", err)
	}
}

// Playwright exits 1 with no failed test in its stats when a spec does not load or nothing matches the filter.
func TestRunE2EThatRanNoTestIsAnError(t *testing.T) {
	launchers(t, `cat <<'EOF'
{"stats":{"expected":0,"unexpected":0},"suites":[],"errors":[{"message":"SyntaxError: Unexpected token"},{"message":"Error: No tests found."}]}
EOF
exit 1`)
	r, err := RunE2E(context.Background(), E2EOptions{Dir: t.TempDir()})
	if err == nil {
		t.Fatalf("a run Playwright itself failed was reported as %+v", r)
	}
	testkit.Contains(t, err.Error(), "exit status 1", "SyntaxError: Unexpected token; Error: No tests found.")
}

// loadTools makes the launchers run a har-to-k6 that writes a script, and returns a k6 that writes summary as its
// export and exits with code.
func loadTools(t *testing.T, summary, code string) string {
	t.Helper()
	launchers(t, `[ "$1" = "`+HARToK6+`" ] || exit 2; echo 'export default function () {}' > "$4"`)
	return tool(t, t.TempDir(), "k6", `[ "$1 $2 $3" = "run --quiet --summary-export" ] || exit 2; cat > "$4" <<'EOF'
`+summary+`
EOF
exit `+code)
}

// chosen runs test once for each launcher, with one that only answers when it was started as that launcher.
func chosen(t *testing.T, test func(t *testing.T)) {
	for launcher, program := range launchertest.Programs {
		t.Run(launcher, func(t *testing.T) {
			launchertest.Install(t, `#!/bin/sh
[ "${0##*/}" = `+program+` ] || { echo "started ${0##*/}" >&2; exit 9; }
[ "$1" != -y ] || shift
if [ "$1" = playwright ]; then echo '{"stats":{"expected":1}}'; else echo 'export default function () {}' > "$4"; fi
`)
			t.Setenv(npmlauncher.Env, launcher)
			test(t)
		})
	}
}

func TestRunsFollowTheChosenLauncher(t *testing.T) {
	k6 := tool(t, t.TempDir(), "k6", `echo '{"metrics":{}}' > "$4"`)
	chosen(t, func(t *testing.T) {
		e2e, err := RunE2E(t.Context(), E2EOptions{Dir: t.TempDir()})
		testkit.Check(t, err)
		testkit.Equal(t, "passed", e2e.Passed, 1)
		_, err = RunLoad(t.Context(), LoadOptions{HAR: "e2e.har", Dir: t.TempDir(), K6: k6})
		testkit.Check(t, err)
	})
}

func TestAMissingLauncherIsNamed(t *testing.T) {
	launchertest.Only(t, "npx")
	t.Setenv(npmlauncher.Env, "bun")
	_, e2e := RunE2E(t.Context(), E2EOptions{Dir: t.TempDir()})
	_, load := RunLoad(t.Context(), LoadOptions{Dir: t.TempDir()})
	for prefix, err := range map[string]error{"playwright: ": e2e, "har-to-k6: ": load} {
		if err == nil {
			t.Fatalf("%swant an error", prefix)
		}
		testkit.Contains(t, err.Error(), prefix+npmlauncher.Env, "install Bun")
	}
}

func TestRunLoadConvertsWrapsAndRuns(t *testing.T) {
	tests := []struct {
		name, summary, code string
		ok                  bool
	}{
		{"thresholds hold", `{"metrics":{"http_req_duration":{"thresholds":{"p(95)<500":false}}}}`, "0", true},
		{"a threshold fails", `{"metrics":{"http_req_duration":{"thresholds":{"p(95)<500":true}}}}`, "99", false},
		{"ok object holds", `{"metrics":{"http_req_duration":{"thresholds":{"p(95)<500":{"ok":true}}}}}`, "0", true},
		{"ok object fails", `{"metrics":{"http_req_duration":{"thresholds":{"p(95)<500":{"ok":false}}}}}`, "99", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			k6 := loadTools(t, tt.summary, tt.code)
			dir := t.TempDir()
			r, err := RunLoad(context.Background(), LoadOptions{HAR: "e2e.har", Dir: dir, K6: k6,
				Thresholds: map[string][]string{"http_req_duration": {"p(95)<500"}}})
			testkit.Check(t, err)
			testkit.Equal(t, "ok", r.OK, tt.ok)
			testkit.Equal(t, "threshold", r.Thresholds["http_req_duration p(95)<500"], tt.ok)
			wrapper, _ := os.ReadFile(filepath.Join(dir, "load.js"))
			testkit.Contains(t, string(wrapper), "import run from './script.js';", `"thresholds":{"http_req_duration":["p(95)<500"]}`, `"vus":1`, `"duration":"10s"`)
		})
	}
}

func TestRunLoadFailures(t *testing.T) {
	good := `{"metrics":{}}`
	tests := []struct {
		name    string
		setup   func(t *testing.T) LoadOptions
		message string
	}{
		{"har-to-k6 fails", func(t *testing.T) LoadOptions {
			launchers(t, "echo bad har >&2; exit 1")
			return LoadOptions{Dir: t.TempDir()}
		}, "har-to-k6: "},
		{"k6 crashes", func(t *testing.T) LoadOptions {
			loadTools(t, good, "0")
			return LoadOptions{Dir: t.TempDir(), K6: tool(t, t.TempDir(), "k6", "echo boom >&2; exit 107")}
		}, "k6 run: "},
		{"no summary", func(t *testing.T) LoadOptions {
			loadTools(t, good, "0")
			return LoadOptions{Dir: t.TempDir(), K6: tool(t, t.TempDir(), "k6", "exit 0")}
		}, "k6 wrote no summary"},
		{"bad summary", func(t *testing.T) LoadOptions {
			k6 := loadTools(t, "{", "0")
			return LoadOptions{Dir: t.TempDir(), K6: k6}
		}, "k6 summary: "},
		{"threshold of an unknown shape", func(t *testing.T) LoadOptions {
			k6 := loadTools(t, `{"metrics":{"m":{"thresholds":{"p(95)<500":"x"}}}}`, "0")
			return LoadOptions{Dir: t.TempDir(), K6: k6}
		}, "threshold m p(95)<500"},
		{"threshold object without ok", func(t *testing.T) LoadOptions {
			k6 := loadTools(t, `{"metrics":{"m":{"thresholds":{"p(95)<500":{}}}}}`, "0")
			return LoadOptions{Dir: t.TempDir(), K6: k6}
		}, `no "ok" field`},
		{"output dir is a file", func(t *testing.T) LoadOptions {
			f := filepath.Join(t.TempDir(), "f")
			testkit.WriteFile(t, f, "", 0o644)
			return LoadOptions{Dir: filepath.Join(f, "sub")}
		}, "not a directory"},
		{"wrapper cannot be written", func(t *testing.T) LoadOptions {
			k6 := loadTools(t, good, "0")
			dir := t.TempDir()
			testkit.Check(t, os.MkdirAll(filepath.Join(dir, "load.js"), 0o755))
			return LoadOptions{Dir: dir, K6: k6}
		}, "load.js"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := RunLoad(context.Background(), tt.setup(t))
			if err == nil || !strings.Contains(err.Error(), tt.message) {
				t.Errorf("err = %v, want %q", err, tt.message)
			}
		})
	}
}

func TestWrapUsesTheGivenShape(t *testing.T) {
	testkit.Contains(t, wrap(LoadOptions{VUs: 5, Duration: "1m"}), `"vus":5`, `"duration":"1m"`)
}

func TestTailKeepsTheEnd(t *testing.T) {
	long := strings.Repeat("a", 3000) + "END"
	testkit.Equal(t, "length", len(tail(long)), 2000)
	testkit.Equal(t, "end", strings.HasSuffix(tail(long), "END"), true)
}
