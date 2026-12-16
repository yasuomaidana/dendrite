package mergecheck

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"Dendrite/pkg/pullrequest"
	"Dendrite/pkg/testkit"
)

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// newRepo is a real repository with one commit on main and a git identity in the environment.
func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, kv := range []string{"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com"} {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
	testkit.GitInit(t, dir, "main")
	commit(t, dir, "README.md")
	return dir
}

func commit(t *testing.T, dir, file string) {
	t.Helper()
	testkit.WriteFile(t, filepath.Join(dir, file), file+"\n", 0o644)
	testkit.Git(t, dir, "add", file)
	testkit.Git(t, dir, "commit", "-q", "-m", "add "+file)
}

// branchWith starts branch at main with one commit that adds file, and returns its tip; main stays checked out.
func branchWith(t *testing.T, dir, branch, file string) string {
	t.Helper()
	testkit.Git(t, dir, "checkout", "-q", "-b", branch)
	commit(t, dir, file)
	tip := testkit.Git(t, dir, "rev-parse", "HEAD")
	testkit.Git(t, dir, "checkout", "-q", "main")
	return tip
}

func noPR(t *testing.T) {
	t.Helper()
	old := viewPR
	viewPR = func(context.Context, string, string) (pullrequest.PullRequest, error) {
		return pullrequest.PullRequest{}, pullrequest.ErrNone
	}
	t.Cleanup(func() { viewPR = old })
}

func stubPR(t *testing.T, pr pullrequest.PullRequest, err error) {
	t.Helper()
	old := viewPR
	viewPR = func(context.Context, string, string) (pullrequest.PullRequest, error) { return pr, err }
	t.Cleanup(func() { viewPR = old })
}

func TestCheck_Ancestor(t *testing.T) {
	dir := newRepo(t)
	tip := branchWith(t, dir, "feat", "a.txt")
	testkit.Git(t, dir, "merge", "-q", "--no-ff", "-m", "merge", "feat")
	got := Check(context.Background(), runGit, dir, "feat", tip, Options{Offline: true})
	testkit.Equal(t, "result", got.String(), "merged into main")
	testkit.Equal(t, "merged", got.Merged(), true)
}

func TestCheck_SquashMergeIsRecognisedOffline(t *testing.T) {
	dir := newRepo(t)
	tip := branchWith(t, dir, "feat", "a.txt")
	testkit.Git(t, dir, "merge", "-q", "--squash", "feat")
	testkit.Git(t, dir, "commit", "-q", "-m", "squash feat")
	got := Check(context.Background(), runGit, dir, "feat", tip, Options{Offline: true})
	testkit.Equal(t, "result", got.String(), "squash-merged into main")
}

func TestCheck_SquashWithMainMovedOn(t *testing.T) {
	dir := newRepo(t)
	tip := branchWith(t, dir, "feat", "a.txt")
	commit(t, dir, "other.txt") // main moves on before the squash
	testkit.Git(t, dir, "merge", "-q", "--squash", "feat")
	testkit.Git(t, dir, "commit", "-q", "-m", "squash feat")
	testkit.Equal(t, "result", Check(context.Background(), runGit, dir, "feat", tip, Options{Offline: true}).How, Squash)
}

func TestCheck_UnmergedBranchIsNotMerged(t *testing.T) {
	dir := newRepo(t)
	tip := branchWith(t, dir, "feat", "a.txt")
	noPR(t)
	for _, offline := range []bool{true, false} {
		testkit.Equal(t, "merged", Check(context.Background(), runGit, dir, "feat", tip, Options{Offline: offline}).Merged(), false)
	}
}

func TestCheck_SquashedThenExtendedIsNotMerged(t *testing.T) {
	dir := newRepo(t)
	branchWith(t, dir, "feat", "a.txt")
	testkit.Git(t, dir, "merge", "-q", "--squash", "feat")
	testkit.Git(t, dir, "commit", "-q", "-m", "squash feat")
	testkit.Git(t, dir, "checkout", "-q", "feat")
	commit(t, dir, "later.txt")
	tip := testkit.Git(t, dir, "rev-parse", "HEAD")
	testkit.Git(t, dir, "checkout", "-q", "main")
	testkit.Equal(t, "merged", Check(context.Background(), runGit, dir, "feat", tip, Options{Offline: true}).Merged(), false)
}

func TestCheck_SquashNeedsNoGitIdentity(t *testing.T) {
	dir := newRepo(t)
	tip := branchWith(t, dir, "feat", "a.txt")
	testkit.Git(t, dir, "merge", "-q", "--squash", "feat")
	testkit.Git(t, dir, "commit", "-q", "-m", "squash feat")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "") // restored when the test ends
		if err := os.Unsetenv(k); err != nil {
			t.Fatal(err)
		}
	}
	testkit.Git(t, dir, "config", "user.useConfigOnly", "true")
	testkit.Equal(t, "merged", Check(context.Background(), runGit, dir, "feat", tip, Options{Offline: true}).Merged(), true)
}

func TestSquashed_Edges(t *testing.T) {
	dir := newRepo(t)
	tip := branchWith(t, dir, "feat", "a.txt")
	base := testkit.Git(t, dir, "rev-parse", "main")
	ctx := context.Background()
	refuses := func(ctx context.Context, dir string, args ...string) (string, error) {
		if slices.Contains(args, "commit-tree") {
			return "", errors.New("read-only object store")
		}
		return runGit(ctx, dir, args...)
	}
	testkit.Equal(t, "the change cannot be rebuilt", squashed(ctx, refuses, dir, tip, "refs/heads/main"), false)
	testkit.Equal(t, "unknown target", squashed(ctx, runGit, dir, tip, "refs/heads/missing"), false)
	testkit.Equal(t, "head is the fork point", squashed(ctx, runGit, dir, base, "refs/heads/main"), false)
	testkit.Git(t, dir, "checkout", "-q", "-b", "empty")
	testkit.Git(t, dir, "commit", "-q", "--allow-empty", "-m", "nothing")
	emptyTip := testkit.Git(t, dir, "rev-parse", "HEAD")
	testkit.Git(t, dir, "checkout", "-q", "main")
	testkit.Git(t, dir, "commit", "-q", "--allow-empty", "-m", "also nothing")
	testkit.Equal(t, "a branch that changes nothing", squashed(ctx, runGit, dir, emptyTip, "refs/heads/main"), false)
}

func TestCheck_PullRequest(t *testing.T) {
	dir := newRepo(t)
	testkit.Git(t, dir, "remote", "add", "origin", "https://example.invalid/r.git")
	tip := branchWith(t, dir, "feat", "a.txt")
	testkit.Git(t, dir, "checkout", "-q", "feat")
	commit(t, dir, "later.txt")
	later := testkit.Git(t, dir, "rev-parse", "HEAD")
	testkit.Git(t, dir, "checkout", "-q", "main")
	merged := func(base, head string) pullrequest.PullRequest {
		return pullrequest.PullRequest{State: pullrequest.StateMerged, Base: base, HeadOID: head}
	}
	cases := map[string]struct {
		pr   pullrequest.PullRequest
		err  error
		head string
		want string
	}{
		"merged, head is the tip":         {merged("main", tip), nil, tip, "pull request merged into main"},
		"merged, tip is behind its head":  {merged("main", later), nil, tip, "pull request merged into main"},
		"branch reused after the PR":      {merged("main", tip), nil, later, ""},
		"merged into an unrelated branch": {merged("elsewhere", tip), nil, tip, ""},
		"still open":                      {pullrequest.PullRequest{State: pullrequest.StateOpen, Base: "main", HeadOID: tip}, nil, tip, ""},
		"head unknown":                    {merged("main", ""), nil, tip, ""},
		"gh fails":                        {pullrequest.PullRequest{}, errors.New("no gh"), tip, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			stubPR(t, c.pr, c.err)
			testkit.Equal(t, "result", Check(context.Background(), runGit, dir, "feat", c.head, Options{}).String(), c.want)
		})
	}
}

func TestCheck_NoRemoteNeverAsksGitHub(t *testing.T) {
	dir := newRepo(t)
	tip := branchWith(t, dir, "feat", "a.txt")
	stubPR(t, pullrequest.PullRequest{State: pullrequest.StateMerged, Base: "main", HeadOID: tip}, nil)
	testkit.Equal(t, "merged", Check(context.Background(), runGit, dir, "feat", tip, Options{}).Merged(), false)
}

func TestCheck_OfflineNeverAsksGitHub(t *testing.T) {
	dir := newRepo(t)
	tip := branchWith(t, dir, "feat", "a.txt")
	stubPR(t, pullrequest.PullRequest{State: pullrequest.StateMerged, Base: "main", HeadOID: tip}, nil)
	testkit.Equal(t, "merged", Check(context.Background(), runGit, dir, "feat", tip, Options{Offline: true}).Merged(), false)
}

func TestCheck_ABranchIsNotMergedIntoItself(t *testing.T) {
	dir := newRepo(t)
	tip := testkit.Git(t, dir, "rev-parse", "main")
	testkit.Equal(t, "merged", Check(context.Background(), runGit, dir, "main", tip, Options{Offline: true}).Merged(), false)
}

func TestResult_ZeroIsEmpty(t *testing.T) {
	testkit.Equal(t, "string", Result{}.String(), "")
}
