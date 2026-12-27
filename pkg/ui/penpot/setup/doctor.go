package setup

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

// Status is the result of a check.
type Status string

// A failed check stops design work. A warning is an optional part, or a check that could not run.
const (
	OK      Status = "ok"
	Warning Status = "warning"
	Failed  Status = "failed"
)

// Check is one thing design work needs.
type Check struct {
	Name   string `json:"name"`
	Status Status `json:"status"`
	Detail string `json:"detail"`
	// Fix is the command, or the step, that repairs it.
	Fix string `json:"fix,omitempty"`
	// asked marks a problem that came up while asking Penpot, which a broken service or token explains.
	asked bool
}

// Report is what the doctor found. OK is false when a check failed.
type Report struct {
	OK     bool     `json:"ok"`
	Checks []Check  `json:"checks"`
	Limits []string `json:"limits"`
}

// Options say what to check.
type Options struct {
	// Root is the working copy.
	Root string
	// TestCommands is whether this dendrite has `test plan` and `test run`.
	TestCommands bool
	// Canvas is the address of Penpot's own MCP server.
	Canvas string
	// Timeout is the limit of each check.
	Timeout time.Duration
}

// limits are what no fix changes.
var limits = []string{
	"penpot_export_svg always fails: Penpot's exporter needs a signed-in session and refuses access tokens",
	"an MCP upstream that needs more than 5 s to start is missing from the first list of tools; ask for the list again",
	"the helpers `dendrite test plan` suggests are often the wrong ones (precision at 1: 0.083): read a helper before using it",
}

// probe is a check that has not run. Its needs are the checks that explain why Penpot could not be asked.
type probe struct {
	name  string
	needs []string
	run   func(context.Context, Options) Check
}

// Doctor runs every check at the same time, each with its own limit. It only reads.
func Doctor(ctx context.Context, o Options) Report {
	probes := allProbes()
	rep := Report{OK: true, Checks: make([]Check, len(probes)), Limits: limits}
	var wg sync.WaitGroup
	for i, p := range probes {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, o.Timeout)
			defer cancel()
			rep.Checks[i] = p.run(ctx, o)
			rep.Checks[i].Name = p.name
		})
	}
	wg.Wait()
	failed := map[string]bool{}
	for i := range rep.Checks {
		c := &rep.Checks[i]
		if c.asked {
			c.blame(probes[i].needs, failed)
		}
		if c.Status == Failed {
			failed[c.Name], rep.OK = true, false
		}
	}
	return rep
}

// blame turns a failure into a warning when a check it needs has failed, so each cause is named once.
func (c *Check) blame(needs []string, failed map[string]bool) {
	for _, need := range needs {
		if failed[need] {
			c.Status, c.Detail, c.Fix = Warning, "not checked", "repair `"+need+"` first"
			return
		}
	}
}

// WriteText prints the report.
func (r Report) WriteText(w io.Writer) {
	mark := map[Status]string{OK: "[✓]", Warning: "[!]", Failed: "[✗]"}
	for _, c := range r.Checks {
		fmt.Fprintf(w, "%s %s: %s\n", mark[c.Status], c.Name, c.Detail)
		if c.Fix != "" {
			fmt.Fprintf(w, "    fix: %s\n", c.Fix)
		}
	}
	fmt.Fprintf(w, "\nKnown limits:\n  - %s\n", strings.Join(r.Limits, "\n  - "))
}
