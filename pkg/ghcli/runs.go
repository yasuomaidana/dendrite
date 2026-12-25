package ghcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ErrRunNotFound means no run carried the correlation token before the attempts ran out.
var ErrRunNotFound = errors.New("ghcli: no workflow run carries the correlation id yet")

// runFields are the JSON fields requested from gh for every run.
const runFields = "databaseId,status,conclusion,displayTitle,url,headSha"

// Run is one workflow run.
type Run struct {
	ID         int64  `json:"databaseId"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	Title      string `json:"displayTitle"`
	URL        string `json:"url"`
	HeadSHA    string `json:"headSha"`
}

// Done reports whether the run has finished, whatever its conclusion.
func (r Run) Done() bool { return r.Status == "completed" }

// Succeeded reports whether the run finished successfully.
func (r Run) Succeeded() bool { return r.Done() && r.Conclusion == "success" }

// WorkflowRun dispatches a workflow_dispatch workflow on ref with the given inputs. It
// returns as soon as GitHub accepts the dispatch; it never waits for the run.
func (c *Client) WorkflowRun(ctx context.Context, workflow, ref string, inputs map[string]string) error {
	args := []string{"workflow", "run", workflow, "--ref", ref}
	keys := make([]string, 0, len(inputs))
	for k := range inputs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "-f", k+"="+inputs[k])
	}
	_, err := c.run(ctx, c.repoArgs(args...)...)
	return err
}

// ListRuns lists the latest runs of a workflow, newest first. An empty event matches all.
func (c *Client) ListRuns(ctx context.Context, workflow, event string, limit int) ([]Run, error) {
	args := []string{"run", "list", "--workflow", workflow, "--limit", strconv.Itoa(limit), "--json", runFields}
	if event != "" {
		args = append(args, "--event", event)
	}
	out, err := c.run(ctx, c.repoArgs(args...)...)
	if err != nil {
		return nil, err
	}
	var runs []Run
	if err := json.Unmarshal([]byte(out), &runs); err != nil {
		return nil, fmt.Errorf("ghcli: decoding run list: %w", err)
	}
	return runs, nil
}

// FindRun looks for the dispatched run whose title contains token (the dispatch id the
// workflow puts in its run-name). It polls up to attempts times, interval apart, and
// returns ErrRunNotFound when none shows up, so the caller can keep the dispatch pending.
func (c *Client) FindRun(ctx context.Context, workflow, token string, attempts int, interval time.Duration) (Run, error) {
	for i := 0; i < attempts; i++ {
		runs, err := c.ListRuns(ctx, workflow, "workflow_dispatch", 20)
		if err != nil {
			return Run{}, err
		}
		for _, r := range runs {
			if strings.Contains(r.Title, token) {
				return r, nil
			}
		}
		if i < attempts-1 {
			if err := c.Wait(ctx, interval); err != nil {
				return Run{}, err
			}
		}
	}
	return Run{}, ErrRunNotFound
}

// RunView returns the current state of one run.
func (c *Client) RunView(ctx context.Context, id int64) (Run, error) {
	out, err := c.run(ctx, c.repoArgs("run", "view", strconv.FormatInt(id, 10), "--json", runFields)...)
	if err != nil {
		return Run{}, err
	}
	var r Run
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		return Run{}, fmt.Errorf("ghcli: decoding run %d: %w", id, err)
	}
	return r, nil
}

// RunCancel asks GitHub to cancel a run.
func (c *Client) RunCancel(ctx context.Context, id int64) error {
	_, err := c.run(ctx, c.repoArgs("run", "cancel", strconv.FormatInt(id, 10))...)
	return err
}

// RunFailedLog returns the log of the failed steps only, cut to its last tail lines
// (tail <= 0 keeps everything), so a failure costs few tokens to read.
func (c *Client) RunFailedLog(ctx context.Context, id int64, tail int) (string, error) {
	out, err := c.run(ctx, c.repoArgs("run", "view", strconv.FormatInt(id, 10), "--log-failed")...)
	if err != nil {
		return "", err
	}
	return lastLines(out, tail), nil
}

func lastLines(s string, n int) string {
	if n <= 0 {
		return s
	}
	lines := strings.Split(s, "\n")
	if len(lines) <= n {
		return s
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}
