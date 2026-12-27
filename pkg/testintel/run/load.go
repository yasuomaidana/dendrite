package run

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"Dendrite/pkg/npmlauncher"
)

// HARToK6 is the pinned converter (Apache-2.0, maintained; DEN-952 research brief).
const HARToK6 = "har-to-k6@0.14.17"

// thresholdsExit is k6's exit code when a threshold fails.
const thresholdsExit = 99

// LoadOptions configure a load run from a HAR recording.
type LoadOptions struct {
	// HAR is the recording to replay (an end-to-end run's HAR).
	HAR string
	// Dir receives script.js, load.js and summary.json.
	Dir string
	// Thresholds are k6 thresholds by metric, e.g. {"http_req_duration": ["p(95)<500"]}.
	Thresholds map[string][]string
	// VUs and Duration shape the run (1 VU for 10s when zero).
	VUs      int
	Duration string
	// K6 is the k6 to run ("k6" from PATH when empty).
	K6 string
}

// LoadResult is what one k6 run reports.
type LoadResult struct {
	Script     string          `json:"script"`
	Summary    string          `json:"summary"`
	Thresholds map[string]bool `json:"thresholds"`
	// OK is true when every threshold held.
	OK bool `json:"ok"`
}

// RunLoad converts the HAR with har-to-k6, which the user's launcher starts (npmlauncher), wraps the script with the thresholds and runs k6. A failed
// threshold is a result; an error means a tool did not run.
func RunLoad(ctx context.Context, opts LoadOptions) (LoadResult, error) {
	if err := os.MkdirAll(opts.Dir, 0o755); err != nil {
		return LoadResult{}, err
	}
	script := filepath.Join(opts.Dir, "script.js")
	if err := convert(ctx, opts.HAR, script); err != nil {
		return LoadResult{}, fmt.Errorf("har-to-k6: %w", err)
	}
	wrapper := filepath.Join(opts.Dir, "load.js")
	if err := os.WriteFile(wrapper, []byte(wrap(opts)), 0o644); err != nil {
		return LoadResult{}, err
	}
	summary := filepath.Join(opts.Dir, "summary.json")
	cmd := exec.CommandContext(ctx, orDefault(opts.K6, "k6"), "run", "--quiet", "--summary-export", summary, wrapper)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == thresholdsExit) {
		return LoadResult{}, fmt.Errorf("k6 run: %v: %s", err, tail(stderr.String()))
	}
	held, err := thresholds(summary)
	if err != nil {
		return LoadResult{}, err
	}
	r := LoadResult{Script: script, Summary: summary, Thresholds: held, OK: true}
	for _, ok := range held {
		r.OK = r.OK && ok
	}
	return r, nil
}

// convert writes the k6 script of a HAR.
func convert(ctx context.Context, har, script string) error {
	cmd, err := npmlauncher.Command(ctx, HARToK6, har, "-o", script)
	if err != nil {
		return err
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, tail(string(out)))
	}
	return nil
}

// wrap is the script k6 runs: the converted default function with the run's options and thresholds.
func wrap(opts LoadOptions) string {
	vus := opts.VUs
	if vus <= 0 {
		vus = 1
	}
	options := map[string]interface{}{"vus": vus, "duration": orDefault(opts.Duration, "10s"), "thresholds": opts.Thresholds}
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	enc.SetEscapeHTML(false) // keep p(95)<500 readable in the script
	_ = enc.Encode(options)
	return "import run from './script.js';\nexport const options = " + strings.TrimSpace(data.String()) + ";\nexport default function () { run(); }\n"
}

// thresholds reads which thresholds held from k6's summary export. k6 writes each threshold either as a
// boolean that is true when it failed (older releases) or as an object {"ok": true} that is true when it held.
func thresholds(summary string) (map[string]bool, error) {
	data, err := os.ReadFile(summary)
	if err != nil {
		return nil, fmt.Errorf("k6 wrote no summary: %w", err)
	}
	var s struct {
		Metrics map[string]struct {
			Thresholds map[string]json.RawMessage `json:"thresholds"`
		} `json:"metrics"`
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("k6 summary: %w", err)
	}
	held := map[string]bool{}
	for metric, m := range s.Metrics {
		for expr, raw := range m.Thresholds {
			ok, err := thresholdHeld(raw)
			if err != nil {
				return nil, fmt.Errorf("k6 summary: threshold %s %s: %w", metric, expr, err)
			}
			held[metric+" "+expr] = ok
		}
	}
	return held, nil
}

// thresholdHeld decodes one threshold value in either of k6's summary shapes.
func thresholdHeld(raw json.RawMessage) (bool, error) {
	var failed bool
	if err := json.Unmarshal(raw, &failed); err == nil {
		return !failed, nil
	}
	var obj struct {
		OK *bool `json:"ok"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return false, err
	}
	if obj.OK == nil {
		return false, errors.New(`no "ok" field`)
	}
	return *obj.OK, nil
}
