package workcopy

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"Dendrite/pkg/testkit"
)

func reportForBranch(t *testing.T, reports []Report, branch string) (Report, bool) {
	t.Helper()
	for _, r := range reports {
		if r.Branch == branch && r.Path == "" {
			return r, true
		}
	}
	return Report{}, false
}

// squashMerge lands the work of branch on main as one new commit, the way a GitHub squash merge does.
func squashMerge(t *testing.T, repo, branch string) {
	t.Helper()
	git(t, repo, "merge", "-q", "--squash", branch)
	git(t, repo, "commit", "-q", "-m", "squash "+branch)
}

// branchWithCommit makes a branch from main holding one commit and leaves main checked out.
func branchWithCommit(t *testing.T, repo, branch, file string) {
	t.Helper()
	git(t, repo, "checkout", "-q", "-b", branch)
	commitIn(t, repo, file)
	git(t, repo, "checkout", "-q", "main")
}

func TestGCRemovesSquashMergedCopyOffline(t *testing.T) {
	repo, _ := newRepo(t)
	ctx := context.Background()
	m := newManager(repo)
	work, _ := m.Create(ctx, "sq", "", "")
	commitIn(t, work, "sq.txt")
	squashMerge(t, repo, "sq/main")

	cs, err := m.List(ctx)
	testkit.Check(t, err)
	testkit.Equal(t, "how", copyFor(t, cs, work).MergedHow, "squash-merged")

	reports, err := m.GC(ctx, GCOptions{Offline: true})
	testkit.Check(t, err)
	r := reportFor(t, reports, work)
	testkit.Equal(t, "action", r.Action, "removed")
	testkit.Equal(t, "reason", r.Reason, "squash-merged into main")
	testkit.Equal(t, "branch deleted", git(t, repo, "branch", "--list", "sq/main"), "")
}

func TestGCSweepsFinishedBranchesWithoutACopy(t *testing.T) {
	repo, _ := newRepo(t)
	ctx := context.Background()
	m := newManager(repo)

	branchWithCommit(t, repo, "done", "done.txt")
	squashMerge(t, repo, "done")
	branchWithCommit(t, repo, "also-done", "also.txt")
	squashMerge(t, repo, "also-done")
	branchWithCommit(t, repo, "wip", "wip.txt")
	git(t, repo, "branch", "fresh/main") // a new trunk nobody committed on yet
	held, _ := m.Create(ctx, "held", "", "")
	commitIn(t, held, "held.txt")
	squashMerge(t, repo, "held/main") // merged, but this copy is the current directory
	m.getwd = func() (string, error) { return held, nil }

	reports, err := m.GC(ctx, GCOptions{Offline: true, DryRun: true})
	testkit.Check(t, err)
	r, ok := reportForBranch(t, reports, "done")
	testkit.Equal(t, "reported", ok, true)
	testkit.Equal(t, "dry run", r.Action, "would remove")
	testkit.Contains(t, r.Reason, "squash-merged into main")
	testkit.Equal(t, "dry run keeps it", git(t, repo, "branch", "--list", "done") != "", true)

	reports, err = m.GC(ctx, GCOptions{Offline: true})
	testkit.Check(t, err)
	r, _ = reportForBranch(t, reports, "done")
	testkit.Equal(t, "action", r.Action, "removed")
	testkit.Equal(t, "deleted", git(t, repo, "branch", "--list", "done"), "")
	for _, kept := range []string{"wip", "fresh/main", "main", "held/main"} {
		testkit.Equal(t, kept+" kept", git(t, repo, "branch", "--list", kept) != "", true)
		if _, swept := reportForBranch(t, reports, kept); swept {
			t.Errorf("%s must not be reported as swept", kept)
		}
	}
}

func TestGCSweepKeepsATrunkWhileASubBranchStillTargetsIt(t *testing.T) {
	repo, _ := newRepo(t)
	m := newManager(repo)
	branchWithCommit(t, repo, "feat/main", "t.txt")
	git(t, repo, "merge", "-q", "--no-ff", "-m", "merge trunk", "feat/main")
	git(t, repo, "checkout", "-q", "-b", "feat/sub", "feat/main")
	commitIn(t, repo, "sub.txt")
	git(t, repo, "checkout", "-q", "main")
	git(t, repo, "config", "branch.feat/sub.dendrite-target", "feat/main")

	reports, err := m.GC(context.Background(), GCOptions{Offline: true})
	testkit.Check(t, err)
	if _, swept := reportForBranch(t, reports, "feat/main"); swept {
		t.Error("the trunk is still the target of feat/sub")
	}
	testkit.Equal(t, "trunk kept", git(t, repo, "branch", "--list", "feat/main") != "", true)
}

func TestGCFetchSeesUpstreamGoneAndWarnsWhenItCannotFetch(t *testing.T) {
	repo, _ := newRepo(t)
	ctx := context.Background()
	remote := filepath.Join(filepath.Dir(repo), "remote.git")
	git(t, repo, "init", "-q", "--bare", remote)
	git(t, repo, "remote", "add", "origin", remote)
	m := newManager(repo)
	branchWithCommit(t, repo, "pr-branch", "p.txt")
	git(t, repo, "push", "-q", "-u", "origin", "pr-branch")
	git(t, repo, "push", "-q", "origin", "pr-branch:kept-elsewhere") // another remote branch still holds the work
	git(t, remote, "branch", "-D", "pr-branch")                      // the remote deleted it after the merge; nobody fetched yet

	var warnings []string
	broken := newManager(repo)
	broken.git = failingGit("fetch")
	_, err := broken.GC(ctx, GCOptions{Fetch: true, DryRun: true, Warn: func(s string) { warnings = append(warnings, s) }})
	testkit.Check(t, err)
	testkit.Equal(t, "warned", len(warnings), 1)
	testkit.Contains(t, warnings[0], "origin failed")
	_, err = broken.GC(ctx, GCOptions{Fetch: true, DryRun: true}) // nil Warn drops it
	testkit.Check(t, err)

	reports, err := m.GC(ctx, GCOptions{Fetch: true})
	testkit.Check(t, err)
	r, _ := reportForBranch(t, reports, "pr-branch")
	testkit.Equal(t, "action", r.Action, "removed")
	testkit.Contains(t, r.Reason, "upstream branch deleted")
}

func TestGCSweepReportsABranchItCannotDelete(t *testing.T) {
	repo, _ := newRepo(t)
	m := newManager(repo)
	branchWithCommit(t, repo, "done", "done.txt")
	squashMerge(t, repo, "done")
	m.git = failingGit("branch -D")
	reports, err := m.GC(context.Background(), GCOptions{Offline: true})
	testkit.Check(t, err)
	r, _ := reportForBranch(t, reports, "done")
	testkit.Equal(t, "action", r.Action, "kept")
	testkit.Contains(t, r.Reason, "injected failure")
}

func TestGCSweepNeedsTheWorktreeList(t *testing.T) {
	repo, _ := newRepo(t)
	m := newManager(repo)
	calls := 0
	m.git = func(ctx context.Context, dir string, args ...string) (string, error) {
		if strings.Join(args, " ") == "worktree list --porcelain" {
			calls++
			if calls > 1 {
				return "", errors.New("worktree list failed")
			}
		}
		return RunGit(ctx, dir, args...)
	}
	reports, err := m.GC(context.Background(), GCOptions{Offline: true})
	testkit.Check(t, err)
	testkit.Equal(t, "nothing swept", len(reports) <= 1, true)
}

func TestCopyMergedReasonDefaultsToAPlainMerge(t *testing.T) {
	testkit.Equal(t, "plain", Copy{MergedInto: "main"}.MergedReason(), "merged into main")
	testkit.Equal(t, "squash", Copy{MergedInto: "main", MergedHow: "squash-merged"}.MergedReason(), "squash-merged into main")
}

func TestLocalBranchesSkipsMalformedLines(t *testing.T) {
	repo, _ := newRepo(t)
	m := newManager(repo)
	m.git = func(context.Context, string, ...string) (string, error) { return "garbage\nmain\tabc\t", nil }
	got := m.localBranches(context.Background())
	testkit.Equal(t, "one branch", len(got), 1)
	testkit.Equal(t, "name", got[0].name, "main")
}

// goneUpstream gives repo an origin, pushes branch to it and deletes it there, as after a closed or merged pull
// request. Commits made by later are on the local branch only.
func goneUpstream(t *testing.T, repo, dir, branch string, later func()) {
	t.Helper()
	remote := filepath.Join(filepath.Dir(repo), "remote.git")
	git(t, repo, "init", "-q", "--bare", remote)
	git(t, repo, "remote", "add", "origin", remote)
	git(t, repo, "push", "-q", "origin", "main")
	git(t, dir, "push", "-q", "-u", "origin", branch)
	later()
	git(t, repo, "push", "-q", "origin", "--delete", branch)
	git(t, repo, "fetch", "-q", "--prune", "origin")
}

func TestGCSweepKeepsCommitsOnlyAGoneUpstreamBranchHolds(t *testing.T) {
	repo, _ := newRepo(t)
	branchWithCommit(t, repo, "topic", "pushed.txt")
	goneUpstream(t, repo, repo, "topic", func() {
		git(t, repo, "checkout", "-q", "topic")
		commitIn(t, repo, "unpushed.txt")
		git(t, repo, "checkout", "-q", "main")
	})

	reports, err := newManager(repo).GC(context.Background(), GCOptions{Offline: true})
	testkit.Check(t, err)
	testkit.Equal(t, "branch kept", git(t, repo, "branch", "--list", "topic") != "", true)
	r, _ := reportForBranch(t, reports, "topic")
	testkit.Equal(t, "action", r.Action, "kept")
	testkit.Equal(t, "reason", r.Reason, "branch without a working copy: upstream branch deleted, but 2 commit(s) are neither merged nor on a remote")
}

func TestGCSweepRemovesAGoneUpstreamBranchOnceItIsMerged(t *testing.T) {
	repo, _ := newRepo(t)
	branchWithCommit(t, repo, "topic", "pushed.txt")
	goneUpstream(t, repo, repo, "topic", func() { squashMerge(t, repo, "topic") })

	reports, err := newManager(repo).GC(context.Background(), GCOptions{Offline: true})
	testkit.Check(t, err)
	r, _ := reportForBranch(t, reports, "topic")
	testkit.Equal(t, "action", r.Action, "removed")
	testkit.Contains(t, r.Reason, "squash-merged into main")
}

func TestCopyWithAGoneUpstreamKeepsItsOnlyCommits(t *testing.T) {
	repo, _ := newRepo(t)
	ctx := context.Background()
	m := newManager(repo)
	work, _ := m.Create(ctx, "topic", "", "")
	commitIn(t, work, "pushed.txt")
	goneUpstream(t, repo, work, "topic/main", func() { commitIn(t, work, "unpushed.txt") })

	reports, err := m.GC(ctx, GCOptions{Offline: true})
	testkit.Check(t, err)
	r := reportFor(t, reports, work)
	testkit.Equal(t, "action", r.Action, "kept")
	testkit.Equal(t, "reason", r.Reason, "2 unpushed commit(s)")
	if _, err = m.Remove(ctx, "topic", RemoveOptions{}); err == nil {
		t.Fatal("a copy holding the only commits must not be removed without force")
	}
	testkit.Contains(t, err.Error(), "2 unpushed commit(s)")
}

func TestCommitsCountAsUnsavedWhenGitCannotTell(t *testing.T) {
	repo, _ := newRepo(t)
	m := newManager(repo)
	m.git = failingGit("rev-list --count")
	testkit.Equal(t, "assumed unsaved", m.unpushed(context.Background(), "main"), 1)
}
