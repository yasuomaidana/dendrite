// Package run executes generated tests through the adopted tools (DEN-954): Playwright's CLI for end-to-end
// regressions and k6 for load, both reading results back as JSON. No model is called here: regressions are
// plain tool runs. Interactive authoring goes through the synapse-test MCP endpoint (dendrite-mcp-hub) instead.
package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"Dendrite/pkg/npmlauncher"
)

// E2EOptions configure a Playwright run.
type E2EOptions struct {
	// Dir is the project holding playwright.config (the working directory of the run).
	Dir string
	// Specs narrows the run to these spec files or patterns; all specs when empty.
	Specs []string
	// Trace records a trace for every test (--trace on).
	Trace bool
}

// E2EResult is what one Playwright run reports.
type E2EResult struct {
	Passed     int      `json:"passed"`
	Failed     int      `json:"failed"`
	Flaky      int      `json:"flaky"`
	Skipped    int      `json:"skipped"`
	DurationMS float64  `json:"duration_ms"`
	Failures   []string `json:"failures,omitempty"`
	// OK is true when nothing failed.
	OK bool `json:"ok"`
}

// playwrightReport is the part of Playwright's JSON reporter output a result needs.
type playwrightReport struct {
	Stats struct {
		Expected   int     `json:"expected"`
		Unexpected int     `json:"unexpected"`
		Flaky      int     `json:"flaky"`
		Skipped    int     `json:"skipped"`
		Duration   float64 `json:"duration"`
	} `json:"stats"`
	Suites []suite `json:"suites"`
	// Errors are failures outside any test: a spec that does not load, or no test matching the filter.
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

type suite struct {
	Title  string  `json:"title"`
	Specs  []spec  `json:"specs"`
	Suites []suite `json:"suites"`
}

type spec struct {
	Title string `json:"title"`
	OK    bool   `json:"ok"`
}

// RunE2E runs `playwright test --reporter=json` in opts.Dir with the user's launcher (npmlauncher). Failing tests are a result, not an error; an
// error means Playwright did not run, wrote no report, or failed without a failed test (a spec that does not
// load, no test found): that run proves nothing, so it is never reported as passed.
func RunE2E(ctx context.Context, opts E2EOptions) (E2EResult, error) {
	args := append([]string{"playwright", "test", "--reporter=json"}, opts.Specs...)
	if opts.Trace {
		args = append(args, "--trace", "on")
	}
	cmd, err := npmlauncher.Command(ctx, args...)
	if err != nil {
		return E2EResult{}, fmt.Errorf("playwright: %w", err)
	}
	cmd.Dir = opts.Dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	var report playwrightReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		return E2EResult{}, fmt.Errorf("playwright wrote no JSON report (%v): %s", errors.Join(runErr, err), tail(stderr.String()))
	}
	s := report.Stats
	if runErr != nil && s.Unexpected == 0 {
		return E2EResult{}, fmt.Errorf("playwright failed without a failed test (%v): %s", runErr, report.errorText())
	}
	r := E2EResult{Passed: s.Expected, Failed: s.Unexpected, Flaky: s.Flaky, Skipped: s.Skipped, DurationMS: s.Duration}
	for _, su := range report.Suites {
		r.Failures = append(r.Failures, failures(su, "")...)
	}
	r.OK = r.Failed == 0
	return r, nil
}

// errorText joins the messages of the failures outside any test.
func (r playwrightReport) errorText() string {
	messages := make([]string, 0, len(r.Errors))
	for _, e := range r.Errors {
		messages = append(messages, e.Message)
	}
	return tail(strings.Join(messages, "; "))
}

// failures lists the titles of the failed specs under a suite, as "file › describe › test".
func failures(s suite, prefix string) []string {
	path := s.Title
	if prefix != "" {
		path = prefix + " › " + s.Title
	}
	var out []string
	for _, sp := range s.Specs {
		if !sp.OK {
			out = append(out, path+" › "+sp.Title)
		}
	}
	for _, child := range s.Suites {
		out = append(out, failures(child, path)...)
	}
	return out
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// tail keeps the end of a tool's error output.
func tail(s string) string {
	if len(s) > 2000 {
		return s[len(s)-2000:]
	}
	return s
}
