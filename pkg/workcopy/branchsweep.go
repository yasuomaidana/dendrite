package workcopy

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"Dendrite/pkg/branchpolicy"
	"Dendrite/pkg/mergecheck"
)

// fetchPrune updates the remote-tracking branches and forgets the ones deleted on the remote, so that a branch
// whose pull request was merged and deleted shows as gone. Failing is not fatal: gc then works from what it knows.
func (m *Manager) fetchPrune(ctx context.Context, warn func(string)) {
	remote := branchpolicy.For(m.repoDir).PushRemote
	if _, err := m.git(ctx, m.repoDir, "fetch", "--prune", remote); err != nil && warn != nil {
		warn("fetch " + remote + " failed, using the last known remote state: " + firstLine(err.Error()))
	}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// localBranch is a local branch with what gc needs to judge it.
type localBranch struct {
	name, tip string
	gone      bool
}

func (m *Manager) localBranches(ctx context.Context) []localBranch {
	out, _ := m.git(ctx, m.repoDir, "for-each-ref", "--format=%(refname:short)\t%(objectname)\t%(upstream:track)", "refs/heads")
	var branches []localBranch
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) == 3 {
			branches = append(branches, localBranch{name: f[0], tip: f[1], gone: strings.Contains(f[2], "[gone]")})
		}
	}
	return branches
}

// sweepBranches deletes the local branches that no working copy or checkout holds and whose work is merged (or
// whose upstream is gone while another remote branch still holds the commits). It leaves protected branches,
// branches with commits of their own that no branch holds yet, and branches that other, unfinished branches still
// merge into; an unmerged branch that lost its upstream is reported as kept. Remote branches are never touched.
func (m *Manager) sweepBranches(ctx context.Context, copies []Copy, opts GCOptions) []Report {
	held, ok := m.heldBranches(ctx, copies)
	if !ok {
		return nil
	}
	all := m.localBranches(ctx)
	finished := map[string]string{}
	var reports []Report
	for _, b := range all {
		if held[b.name] || branchpolicy.ForBranch(m.repoDir, b.name).IsProtected(b.name) {
			continue
		}
		if why := m.finished(ctx, b, opts.Offline); why != "" {
			finished[b.name] = why
		} else if b.gone {
			reports = append(reports, Report{Branch: b.name, Action: "kept", Reason: fmt.Sprintf(
				"branch without a working copy: upstream branch deleted, but %d commit(s) are neither merged nor on a remote", m.unpushed(ctx, b.tip))})
		}
	}
	for _, b := range all {
		if why, ok := finished[b.name]; ok && !m.hasUnfinishedDependant(b.name, all, finished) {
			reports = append(reports, m.deleteBranch(ctx, b.name, why, opts.DryRun))
		}
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].Branch < reports[j].Branch })
	return reports
}

// heldBranches names the branches checked out in a worktree or held by a copy; false when worktrees cannot be listed.
func (m *Manager) heldBranches(ctx context.Context, copies []Copy) (map[string]bool, bool) {
	wts, err := m.worktrees(ctx)
	if err != nil {
		return nil, false
	}
	held := map[string]bool{}
	for _, e := range wts {
		held[e.branch] = true
	}
	for _, c := range copies {
		held[c.Branch] = true
	}
	return held, true
}

// deleteBranch removes one finished branch (or says it would), reporting a failure instead of stopping the run.
func (m *Manager) deleteBranch(ctx context.Context, name, why string, dryRun bool) Report {
	r := Report{Branch: name, Action: "removed", Reason: "branch without a working copy: " + why}
	if dryRun {
		r.Action = "would remove"
	} else if _, err := m.git(ctx, m.repoDir, "branch", "-D", name); err != nil {
		r.Action, r.Reason = "kept", firstLine(err.Error())
	}
	return r
}

// finished says why a branch's work is done, or "". A branch that only points at a commit of its target's own
// history was never worked on: it is a new trunk, not a finished one.
func (m *Manager) finished(ctx context.Context, b localBranch, offline bool) string {
	if b.gone && m.unpushed(ctx, b.tip) == 0 {
		return "upstream branch deleted"
	}
	res := m.mergedInto(ctx, b.tip, b.name, offline)
	if !res.Merged() || (res.How == mergecheck.Ancestor && m.onMainline(ctx, b.tip, res.Ref)) {
		return ""
	}
	return res.String()
}

// onMainline reports whether tip is a commit of the first-parent history of ref.
func (m *Manager) onMainline(ctx context.Context, tip, ref string) bool {
	mainline, _ := m.git(ctx, m.repoDir, "rev-list", "--first-parent", ref)
	return strings.Contains(mainline, tip)
}

// hasUnfinishedDependant reports whether a branch that is not itself finished merges into branch.
func (m *Manager) hasUnfinishedDependant(branch string, all []localBranch, finished map[string]string) bool {
	for _, o := range all {
		if _, done := finished[o.name]; !done && o.name != branch && branchpolicy.ForBranch(m.repoDir, o.name).Branch == branch {
			return true
		}
	}
	return false
}

// unpushed counts the commits of rev that no remote-tracking branch holds. It is how a branch whose upstream was
// deleted is judged: git forgets what that upstream held, so only what is still on a remote is known to be safe.
// When git cannot tell, the answer is that there is something to lose.
func (m *Manager) unpushed(ctx context.Context, rev string) int {
	n := 1
	if out, err := m.git(ctx, m.repoDir, "rev-list", "--count", rev, "--not", "--remotes"); err == nil {
		fmt.Sscanf(out, "%d", &n)
	}
	return n
}
