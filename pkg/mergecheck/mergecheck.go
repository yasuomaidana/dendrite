// Package mergecheck says whether the work of a local branch has already reached the branch it was meant for.
// A plain merge shows in git's history. A squash merge does not: its commit is new, so the branch tip is never an
// ancestor of the target. This package recognises both, and, when asked online, a merged pull request.
package mergecheck

import (
	"context"
	"strings"

	"Dendrite/pkg/branchpolicy"
	"Dendrite/pkg/pullrequest"
)

// Git runs a git sub-command in dir and returns its trimmed stdout.
type Git func(ctx context.Context, dir string, args ...string) (string, error)

// How says by what evidence a branch counts as merged.
type How string

// The evidence, cheapest first.
const (
	Ancestor    How = "merged"
	Squash      How = "squash-merged"
	PullRequest How = "pull request merged"
)

// Result is where a merged branch went and how that was known. The zero Result means not merged.
type Result struct {
	// Into is the branch that holds the work.
	Into string
	How  How
	// Ref is the git ref of Into the evidence was found in; empty for a pull request, which GitHub vouches for.
	Ref string
}

// Merged reports whether the work was found in another branch.
func (r Result) Merged() bool { return r.Into != "" }

// String reads like "squash-merged into main".
func (r Result) String() string {
	if !r.Merged() {
		return ""
	}
	return string(r.How) + " into " + r.Into
}

// Options tunes a check.
type Options struct {
	// Offline skips the question to GitHub, so only what the local repository knows decides.
	Offline bool
}

// viewPR is a seam so the pull request question is testable without GitHub.
var viewPR = pullrequest.View

// Check looks for the work of branch (whose tip is head) in the branches it merges into: its recorded target and
// the protected branches, each locally and on the target remote. It returns the zero Result when none holds it.
func Check(ctx context.Context, git Git, dir, branch, head string, opts Options) Result {
	policy := branchpolicy.ForBranch(dir, branch)
	var refs []refTarget
	for _, target := range policy.Protected() {
		if target == branch {
			continue // a branch is never merged into itself
		}
		for _, ref := range []string{"refs/heads/" + target, "refs/remotes/" + policy.Remote + "/" + target, "refs/remotes/origin/" + target} {
			if _, err := git(ctx, dir, "rev-parse", "--verify", "--quiet", ref); err == nil {
				refs = append(refs, refTarget{name: target, ref: ref})
			}
		}
	}
	for _, t := range refs {
		if _, err := git(ctx, dir, "merge-base", "--is-ancestor", head, t.ref); err == nil {
			return Result{Into: t.name, How: Ancestor, Ref: t.ref}
		}
	}
	for _, t := range refs {
		if squashed(ctx, git, dir, head, t.ref) {
			return Result{Into: t.name, How: Squash, Ref: t.ref}
		}
	}
	if !opts.Offline {
		return viaPullRequest(ctx, git, dir, branch, head, policy)
	}
	return Result{}
}

type refTarget struct{ name, ref string }

// squashed reports whether target holds a commit with the same change as everything head added since it left
// target. The change is rebuilt as one commit (head's tree on the fork point) and compared by patch id, which
// is how git cherry sees a squash merge. That commit is thrown away, so it carries its own identity: the answer must
// not depend on the user having configured one.
func squashed(ctx context.Context, git Git, dir, head, target string) bool {
	base, err := git(ctx, dir, "merge-base", target, head)
	if err != nil || base == "" || base == head {
		return false
	}
	// A branch that changes nothing has no change to find: git cherry would match it to any empty commit.
	if _, err := git(ctx, dir, "diff", "--quiet", base, head); err == nil {
		return false
	}
	one, err := git(ctx, dir, "-c", "user.name=dendrite", "-c", "user.email=dendrite@localhost",
		"commit-tree", head+"^{tree}", "-p", base, "-m", "squashed")
	if err != nil || one == "" {
		return false
	}
	out, err := git(ctx, dir, "cherry", target, one)
	return err == nil && strings.HasPrefix(out, "-")
}

// viaPullRequest trusts GitHub when its merged pull request for branch went to a branch the work may merge into
// and the local tip is what that pull request carried (a branch reused for later work is not merged).
func viaPullRequest(ctx context.Context, git Git, dir, branch, head string, policy branchpolicy.Target) Result {
	if remotes, err := git(ctx, dir, "remote"); err != nil || remotes == "" {
		return Result{} // GitHub cannot know a repository that has no remote
	}
	pr, err := viewPR(ctx, dir, branch)
	if err != nil || !pr.Merged() || !policy.IsProtected(pr.Base) || pr.HeadOID == "" {
		return Result{}
	}
	if pr.HeadOID != head {
		if _, err := git(ctx, dir, "merge-base", "--is-ancestor", head, pr.HeadOID); err != nil {
			return Result{}
		}
	}
	return Result{Into: pr.Base, How: PullRequest}
}
