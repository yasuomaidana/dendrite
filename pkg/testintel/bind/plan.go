package bind

import (
	"context"
	"path/filepath"

	"Dendrite/pkg/projectid"
	"Dendrite/pkg/testintel/decompose"
)

// PlanResult is what `dendrite test plan` and the dendrite_test_plan MCP tool answer: the description's typed
// steps (with the rung that wrote them) and the binding of each step.
type PlanResult struct {
	Description string           `json:"description"`
	Steps       decompose.Result `json:"steps"`
	Binding     Report           `json:"binding"`
	// ReuseRate is the share of steps bound to an existing helper.
	ReuseRate float64 `json:"reuse_rate"`
}

// PlanOptions configure both stages.
type PlanOptions struct {
	Decompose decompose.Options
	Bind      Options
}

// Plan breaks description into steps, then binds them.
func Plan(ctx context.Context, description string, opts PlanOptions) (PlanResult, error) {
	steps, err := decompose.Decompose(ctx, description, opts.Decompose)
	if err != nil {
		return PlanResult{}, err
	}
	report := Bind(ctx, steps.Steps, opts.Bind)
	reused := 0
	for _, b := range report.Bindings {
		if b.Decision == Reuse {
			reused++
		}
	}
	return PlanResult{Description: description, Steps: steps, Binding: report, ReuseRate: float64(reused) / float64(len(report.Bindings))}, nil
}

// DefaultCache is the bindings cache under the Dendrite home ($DENDRITE_HOME/cache/testintel-bind). Without a
// home it is nil, which caches nothing, rather than a directory relative to wherever the command runs.
func DefaultCache() *Cache {
	home, err := projectid.HomeDir()
	if err != nil {
		return nil
	}
	return &Cache{Dir: filepath.Join(home, "cache", "testintel-bind")}
}
