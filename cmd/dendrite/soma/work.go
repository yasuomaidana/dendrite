package soma

import (
	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/cmd/dendrite/internal/planecli"
	"Dendrite/pkg/agentjobs"
	"Dendrite/pkg/devtool"
	"Dendrite/pkg/ticketlock"
	"Dendrite/pkg/workcopy"
	"cmp"
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
)

// workSub builds one subcommand of `dendrite work`.
func workSub(use string, aliases []string, short string, args cobra.PositionalArgs, run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{Use: use, Aliases: aliases, Short: short, Args: args, RunE: run}
}

// newWorkCmd builds `dendrite work`: model-owned working copies in dendrite-work/.
func NewWorkCmd() *cobra.Command {
	cmd := cli.NewGroupCmd("work", "Manage model-owned working copies in dendrite-work/ (create, list, remove, auto-clean merged)", "soma",
		"workcopy", "wc")
	cmd.Long = "Model-owned working copies live in dendrite-work/ next to the main checkout ($DENDRITE_WORK_DIR overrides)."
	cmd.Example = "dendrite work new DEN-123\n" +
		"dendrite work list --json\n" +
		"dendrite work done DEN-123 --force\n" +
		"dendrite work gc --dry-run\n" +
		"dendrite work adopt\n" +
		"dendrite work dispose"

	var branch, base, target string
	var noTicketGuard bool
	newCmd := &cobra.Command{
		Use:     "new <name>",
		Aliases: []string{"create"},
		Short:   "Create an isolated working copy (branch <TICKET>-<slug>/main, or <ROOT>-<slug>/<TICKET>-<slug> for a sub-ticket)",
		Args:    cli.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runWorkNew(cmd.Context(), args[0], branch, base, target, noTicketGuard, cmd.OutOrStdout())
		},
	}
	newCmd.Flags().BoolVar(&noTicketGuard, "no-ticket-guard", false, "Do not check or start the ticket in Plane (env "+devtool.TicketGuardEnv+"=off)")
	newCmd.Flags().StringVar(&branch, "branch", "", "Branch to create (default: named after the ticket and its parent, else <name>/main)")
	newCmd.Flags().StringVar(&base, "base", "", "Commit-ish to start from (default HEAD, or the parent ticket's feature branch)")
	newCmd.Flags().StringVar(&target, "target", "", "Branch the work merges into (default: the trunk of the parent ticket, else the integration branch)")

	list := workSub("list", []string{"ls"}, "List working copies and their cleanup status", cli.NoArgs,
		func(cmd *cobra.Command, _ []string) error { return runWorkList(cmd.Context(), cmd.OutOrStdout()) })

	var force bool
	done := workSub("done <name|path>", []string{"remove", "rm"}, "Remove a copy (refuses uncommitted/unpushed work unless --force)", cli.ExactArgs(1),
		func(cmd *cobra.Command, args []string) error {
			return runWorkDone(cmd.Context(), args[0], force, cmd.OutOrStdout())
		})
	done.Flags().BoolVar(&force, "force", false, "Remove even with uncommitted or unpushed work, and delete the branch")

	var gcDryRun, gcOffline bool
	gc := workSub("gc", []string{"prune"}, "Remove copies and branches that are merged (also squash-merged, or by pull request) or whose upstream is gone with nothing left to lose, and clean", cli.NoArgs,
		func(cmd *cobra.Command, _ []string) error {
			return runWorkGC(cmd.Context(), gcDryRun, gcOffline, cmd.OutOrStdout())
		})
	gc.Long = "Removes the working copies, and the local branches that have no copy, whose work is merged: by a merge, by a squash\n" +
		"merge (recognised from the history), or by a merged pull request (asked of GitHub). A branch whose upstream was\n" +
		"deleted goes too, but only when another remote branch still holds its commits. It first fetches with --prune so deletions on the remote are seen.\n" +
		"With --offline it neither fetches nor asks GitHub. Copies with uncommitted or unpushed work, protected branches\n" +
		"and branches with commits no branch holds yet are kept; remote branches are never deleted."
	cli.AddDryRunFlag(gc, &gcDryRun)
	gc.Flags().BoolVar(&gcOffline, "offline", false, "Do not fetch and do not ask GitHub about pull requests")

	var adoptDryRun bool
	adopt := workSub("adopt", nil, "Move this repo's worktrees that live outside dendrite-work/ into it", cli.NoArgs,
		func(cmd *cobra.Command, _ []string) error {
			return runWorkAdopt(cmd.Context(), adoptDryRun, cmd.OutOrStdout())
		})
	cli.AddDryRunFlag(adopt, &adoptDryRun)

	cmd.AddCommand(newCmd, list, done, gc, adopt, newWorkDisposeCmd())
	return cmd
}

// ticketShaped matches names like DEN-123 or KAKEBO-12.
var ticketShaped = regexp.MustCompile(`^[A-Z][A-Z0-9]*-[0-9]+$`)

// startTicketForCopy starts the ticket a working copy is named after: it must exist, and it moves to In Progress
// before any code is written, so the board shows the work from its first minute.
func startTicketForCopy(ctx context.Context, name string, noTicketGuard bool, out io.Writer) error {
	if !ticketShaped.MatchString(name) || noTicketGuard || !devtool.GuardEnabled() {
		return nil
	}
	g, err := devtool.EnsureTicketInProgress(ctx, "", name, devtool.GuardStart, false)
	if err != nil {
		return err
	}
	switch {
	case g.Note != "":
		fmt.Fprintf(out, "[✓] %s\n", g.Note)
	case g.Skipped != "":
		fmt.Fprintf(out, "[!] ticket %s not checked: %s\n", name, g.Skipped)
	}
	return nil
}

func runWorkNew(ctx context.Context, name, branch, base, target string, noTicketGuard bool, out io.Writer) error {
	if err := startTicketForCopy(ctx, name, noTicketGuard, out); err != nil {
		return err
	}
	wt, err := prepareWorkTarget(ctx, name, base, target, ticketShaped.MatchString(name) && !noTicketGuard && devtool.GuardEnabled(), out)
	if err != nil {
		return err
	}
	copyName := cmp.Or(wt.Copy, name)
	branch = cmp.Or(branch, wt.Work, workcopy.DefaultBranch(name))
	path, err := cli.NewWorkManager().Create(ctx, copyName, branch, wt.Base)
	if err != nil {
		return err
	}
	recordWorkTarget(branch, wt, out)
	fmt.Fprintf(out, "[✓] Working copy created: %s\n", path)
	if ticketShaped.MatchString(name) && !noTicketGuard && devtool.GuardEnabled() {
		ClaimInCopy(ctx, name, path, out)
	}
	fmt.Fprintf(out, "    cd %s\n", path)
	return nil
}

// claimInCopy claims the ticket for the new working copy, which opens the edit lock there. The copy already
// exists, so a failure is a warning that says how to claim by hand, not an error.
func ClaimInCopy(ctx context.Context, ticket, path string, out io.Writer) {
	client, err := planecli.NewPlaneClient()
	if err == nil {
		var res ticketlock.ClaimResult
		if res, err = planecli.LifecycleIn(client, path).Claim(ctx, ticket, ticketlock.ClaimOptions{}); err == nil {
			fmt.Fprintf(out, "[✓] Claimed %s for this copy (session %s)\n", res.Ticket, res.SessionID)
			return
		}
	}
	fmt.Fprintf(out, "[!] %s is not claimed: %v\n    claim it before editing: dendrite chronos claim %s --worktree %s\n", ticket, err, ticket, path)
}

func runWorkList(ctx context.Context, out io.Writer) error {
	m := cli.NewWorkManager()
	copies, err := m.List(ctx)
	if err != nil {
		return err
	}
	if cli.Globals.JSON {
		if copies == nil {
			copies = []workcopy.Copy{}
		}
		return cli.WriteJSON(out, copies)
	}

	root, err := m.Root(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "[+] Working copies in %s (%d):\n", root, len(copies))
	for _, c := range copies {
		fmt.Fprintf(out, "  - %-40s %-30s %s\n", c.Path, c.Branch, copyStatus(c))
	}
	return nil
}

func copyStatus(c workcopy.Copy) string {
	var parts []string
	if c.Story {
		parts = append(parts, "story")
	}
	if c.Dirty {
		parts = append(parts, "dirty")
	}
	if c.Ahead > 0 {
		parts = append(parts, fmt.Sprintf("%d unpushed", c.Ahead))
	}
	if c.Untouched {
		parts = append(parts, "no commits")
	}
	if c.MergedInto != "" {
		parts = append(parts, c.MergedReason())
	}
	if c.UpstreamGone {
		parts = append(parts, "upstream gone")
	}
	if len(parts) == 0 {
		return "active"
	}
	return strings.Join(parts, ", ")
}

func runWorkDone(ctx context.Context, target string, force bool, out io.Writer) error {
	report, err := cli.NewWorkManager().Remove(ctx, target, workcopy.RemoveOptions{Force: force})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "[✓] %s %s (%s)\n", report.Action, report.Path, report.Reason)
	return nil
}

func runWorkGC(ctx context.Context, dryRun, offline bool, out io.Writer) error {
	reports, err := cli.NewWorkManager().GC(ctx, workcopy.GCOptions{
		DryRun:  dryRun,
		Offline: offline,
		Fetch:   !offline,
		Warn:    func(msg string) { fmt.Fprintf(out, "[!] %s\n", msg) },
		InUse:   agentjobs.NewLedger("").WorktreeInUse(),
	})
	if err != nil {
		return err
	}
	printWorkReports(out, reports, true)
	return nil
}

func runWorkAdopt(ctx context.Context, dryRun bool, out io.Writer) error {
	reports, err := cli.NewWorkManager().Adopt(ctx, workcopy.GCOptions{
		DryRun: dryRun,
		InUse:  agentjobs.NewLedger("").WorktreeInUse(),
	})
	if err != nil {
		return err
	}
	if len(reports) == 0 {
		fmt.Fprintln(out, "[✓] No worktrees outside dendrite-work/ to adopt")
		return nil
	}
	printWorkReports(out, reports, true)
	return nil
}

// printWorkReports prints one line per report; with verbose=false only removals are shown.
func printWorkReports(out io.Writer, reports []workcopy.Report, verbose bool) {
	for _, r := range reports {
		if !verbose && r.Action != "removed" {
			continue
		}
		mark := "[✓]"
		if r.Action == "kept" {
			mark = "[=]"
		}
		what := r.Path
		if what == "" {
			what = "branch " + r.Branch
		}
		fmt.Fprintf(out, "%s %s %s (%s)\n", mark, r.Action, what, r.Reason)
	}
}

// autoCleanWorkCopies removes merged, clean working copies after a session
// command. It never fails the caller: problems are printed as warnings.
func AutoCleanWorkCopies(ctx context.Context, out io.Writer) {
	reports, err := cli.NewWorkManager().GC(ctx, workcopy.GCOptions{Offline: true, InUse: agentjobs.NewLedger("").WorktreeInUse()})
	if err != nil {
		fmt.Fprintf(out, "[!] Working-copy cleanup skipped: %v\n", err)
		return
	}
	printWorkReports(out, reports, false)
}
