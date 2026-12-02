// Package ghcli wraps the GitHub CLI (`gh`) in typed calls for workflow dispatch, run
// tracking, self-hosted runner management and the fork pull request policy. Every call goes
// through an injectable executor, so tests never reach GitHub.
package ghcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"Dendrite/pkg/tracker/github"
)

// Executor runs one command and returns its trimmed standard output.
type Executor = github.CommandExecutor

// ErrNoGH is returned when the gh binary is not installed.
var ErrNoGH = errors.New("gh is not installed: install the GitHub CLI and run `gh auth login`")

// ErrNoAuth is returned when gh is installed but not logged in.
var ErrNoAuth = errors.New("gh is not authenticated: run `gh auth login`")

// ErrNoRepo is returned by calls that need an explicit "owner/repo".
var ErrNoRepo = errors.New("ghcli: this call needs an explicit repository (owner/repo)")

// Client talks to one repository through gh.
type Client struct {
	// Repo is "owner/repo". Empty lets gh infer it from the current directory where it can.
	Repo string
	// Exec runs gh.
	Exec Executor
	// Wait pauses between polls; tests replace it so they never sleep.
	Wait func(ctx context.Context, d time.Duration) error
}

// New returns a client for repo that runs the real gh.
func New(repo string) *Client {
	return &Client{Repo: repo, Exec: &github.DefaultCommandExecutor{}, Wait: sleep}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// run executes `gh args...` and maps the common failures to actionable errors.
func (c *Client) run(ctx context.Context, args ...string) (string, error) {
	out, err := c.Exec.Execute(ctx, "gh", args...)
	if err != nil {
		return out, mapError(err)
	}
	return out, nil
}

func mapError(err error) error {
	if errors.Is(err, exec.ErrNotFound) {
		return ErrNoGH
	}
	msg := err.Error()
	if strings.Contains(msg, "gh auth login") || strings.Contains(msg, "not logged into") {
		return fmt.Errorf("%w: %v", ErrNoAuth, err)
	}
	return err
}

// repoArgs adds the -R flag when the client has an explicit repository.
func (c *Client) repoArgs(args ...string) []string {
	if c.Repo == "" {
		return args
	}
	return append(args, "-R", c.Repo)
}

// api calls `gh api` on a repository path such as "actions/runners" and decodes the JSON
// reply into out when out is not nil.
func (c *Client) api(ctx context.Context, out any, method, path string, fields ...string) error {
	if c.Repo == "" {
		return ErrNoRepo
	}
	args := []string{"api", "-X", method, "repos/" + c.Repo + "/" + path}
	for _, f := range fields {
		args = append(args, "-f", f)
	}
	body, err := c.run(ctx, args...)
	if err != nil {
		return err
	}
	if out == nil || strings.TrimSpace(body) == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(body), out); err != nil {
		return fmt.Errorf("ghcli: decoding gh api %s: %w", path, err)
	}
	return nil
}
