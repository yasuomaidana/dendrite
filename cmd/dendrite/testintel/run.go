package testintel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/pkg/npmlauncher"
	"Dendrite/pkg/testintel/run"

	"github.com/spf13/cobra"
)

// runFlags are the options of `dendrite test run`.
type runFlags struct {
	e2e, load, trace bool
	dir, out, har    string
	thresholds       []string
	vus              int
	duration         string
}

// NewRunCmd builds `dendrite test run`: Playwright end-to-end runs and k6 load runs from a HAR, with no model in
// the loop.
func NewRunCmd() *cobra.Command {
	var f runFlags
	cmd := &cobra.Command{
		Use:   "run [specs...]",
		Short: "Run end-to-end tests with Playwright (--e2e) or a load test from a HAR with k6 (--load)",
		Long: "--e2e runs `playwright test --reporter=json` in --dir and writes the result as JSON to --out.\n" +
			"--load converts --from-har with har-to-k6, adds the --threshold checks and runs k6; it fails when a\n" +
			"threshold does not hold. No model is called: regressions are plain tool runs.\n" +
			"Playwright and har-to-k6 are started with bunx when Bun is installed, otherwise with npx; set\n" +
			npmlauncher.Env + " to bun or npx to choose (docs/guides/mcp-upstreams.md).",
		Example: "dendrite test run --e2e --dir ../web-app e2e/login.spec.ts\n" +
			"dendrite test run --load --from-har e2e.har --threshold 'http_req_duration=p(95)<500' --vus 5 --duration 30s",
		RunE: func(cmd *cobra.Command, args []string) error {
			if f.e2e == f.load {
				return cli.UsageErrorf("choose one of --e2e or --load")
			}
			if f.load {
				return runLoad(cmd.Context(), cmd.OutOrStdout(), f)
			}
			return runE2E(cmd.Context(), cmd.OutOrStdout(), f, args)
		},
	}
	fl := cmd.Flags()
	fl.BoolVar(&f.e2e, "e2e", false, "Run Playwright end-to-end specs")
	fl.BoolVar(&f.load, "load", false, "Run a k6 load test converted from --from-har")
	fl.BoolVar(&f.trace, "trace", false, "Record a Playwright trace for every test")
	fl.StringVar(&f.dir, "dir", ".", "Project holding playwright.config (--e2e) or where the k6 files go (--load)")
	fl.StringVar(&f.out, "out", "test-results/dendrite-e2e.json", "Where --e2e writes its JSON result, relative to --dir")
	fl.StringVar(&f.har, "from-har", "", "HAR recording to replay with --load")
	fl.StringArrayVar(&f.thresholds, "threshold", nil, "k6 threshold as metric=expression, repeatable")
	fl.IntVar(&f.vus, "vus", 1, "Virtual users for --load")
	fl.StringVar(&f.duration, "duration", "10s", "Duration of --load")
	return cmd
}

func runE2E(ctx context.Context, out io.Writer, f runFlags, specs []string) error {
	r, err := run.RunE2E(ctx, run.E2EOptions{Dir: f.dir, Specs: specs, Trace: f.trace})
	if err != nil {
		return err
	}
	path := filepath.Join(f.dir, f.out)
	data, _ := json.MarshalIndent(r, "", "  ")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return err
	}
	var failure error
	if !r.OK {
		failure = fmt.Errorf("%d end-to-end test(s) failed", r.Failed)
	}
	return report(out, r, func() { printE2E(out, r, path) }, failure)
}

func runLoad(ctx context.Context, out io.Writer, f runFlags) error {
	if f.har == "" {
		return cli.UsageErrorf("--load needs --from-har")
	}
	thresholds := map[string][]string{}
	for _, t := range f.thresholds {
		metric, expr, ok := strings.Cut(t, "=")
		if !ok || metric == "" || expr == "" {
			return cli.UsageErrorf("--threshold %q: want metric=expression", t)
		}
		thresholds[metric] = append(thresholds[metric], expr)
	}
	r, err := run.RunLoad(ctx, run.LoadOptions{HAR: f.har, Dir: f.dir, Thresholds: thresholds, VUs: f.vus, Duration: f.duration})
	if err != nil {
		return err
	}
	var failure error
	if !r.OK {
		failure = errors.New("a load threshold did not hold")
	}
	return report(out, r, func() { printLoad(out, r) }, failure)
}

// report writes a result as JSON under --json and as text otherwise, and returns failure in both forms, so the
// exit code does not depend on the output format.
func report(out io.Writer, result interface{}, text func(), failure error) error {
	if cli.Globals.JSON {
		return errors.Join(cli.WriteJSON(out, result), failure)
	}
	text()
	return failure
}

func printE2E(out io.Writer, r run.E2EResult, path string) {
	fmt.Fprintf(out, "[+] %d passed, %d failed, %d flaky, %d skipped in %.1fs; result in %s\n",
		r.Passed, r.Failed, r.Flaky, r.Skipped, r.DurationMS/1000, path)
	for _, name := range r.Failures {
		fmt.Fprintf(out, "    - %s\n", name)
	}
}

func printLoad(out io.Writer, r run.LoadResult) {
	fmt.Fprintf(out, "[+] k6 ran %s; summary in %s\n", r.Script, r.Summary)
	for name, held := range r.Thresholds {
		fmt.Fprintf(out, "    %s %s\n", map[bool]string{true: "✓", false: "✗"}[held], name)
	}
}
