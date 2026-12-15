package workcopy

import (
	"context"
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
// whose upstream is gone). It leaves protected branches, branches with commits of their own that no branch holds
// yet, and branches that other, unfinished branches still merge into. Remote branches are never touched.
func (m *Manager) sweepBranches(ctx context.Context, copies []Copy, opts GCOptions) []Report {
	wts, err := m.worktrees(ctx)
	if err != nil {
		return nil
	}
	held := map[string]bool{}
	for _, e := range wts {
		held[e.branch] = true
	}
	for _, c := range copies {
		held[c.Branch] = true
	}
	all := m.localBranches(ctx)
	finished := map[string]string{}
	for _, b := range all {
		if held[b.name] || branchpolicy.ForBranch(m.repoDir, b.name).IsProtected(b.name) {
			continue
		}
		if why := m.finished(ctx, b, opts.Offline); why != "" {
			finished[b.name] = why
		}
	}
	var reports []Report
	for _, b := range all {
		why, ok := finished[b.name]
		if !ok || m.hasUnfinishedDependant(b.name, all, finished) {
			continue
		}
		r := Report{Branch: b.name, Action: "removed", Reason: "branch without a working copy: " + why}
		switch {
		case opts.DryRun:
			r.Action = "would remove"
		default:
			if _, err := m.git(ctx, m.repoDir, "branch", "-D", b.name); err != nil {
				r.Action, r.Reason = "kept", firstLine(err.Error())
			}
		}
		reports = append(reports, r)
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].Branch < reports[j].Branch })
	return reports
}

// finished says why a branch's work is done, or "". A branch that only points at a commit of its target's own
// history was never worked on: it is a new trunk, not a finished one.
func (m *Manager) finished(ctx context.Context, b localBranch, offline bool) string {
	if b.gone {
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
