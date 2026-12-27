// Package design holds `dendrite chronos design`: the Penpot designs attached to tickets.
package design

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/cmd/dendrite/internal/planecli"
	"Dendrite/pkg/personalcontext/canvas"
	"Dendrite/pkg/ticketlock"
	"Dendrite/pkg/ticketlock/driftcheck"
	"Dendrite/pkg/tracker/plane"
	penpotdesign "Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/drift"

	"github.com/spf13/cobra"
)

// NewCmd builds `chronos design`.
func NewCmd() *cobra.Command {
	cmd := cli.NewGroupCmd("design", "Attach Penpot designs to tickets", "")
	cmd.AddCommand(newLinkCmd(), newCheckCmd())
	return cmd
}

func newLinkCmd() *cobra.Command {
	var ac int
	cmd := &cobra.Command{
		Use:   "link <ticket> <frame-url>",
		Short: "Attach a Penpot board to a ticket, so `chronos context` shows its design tokens and components",
		Long: "Stores the link next to the project's other Penpot relations and posts it as a comment on the ticket. Copy the\n" +
			"link in Penpot with one board selected; with no board selected the whole file is linked. A ticket may have\n" +
			"several links; linking the same board for the same criterion again replaces the link. Penpot is not called.",
		Example: "dendrite chronos design link DEN-377 'http://localhost:9000/#/workspace?file-id=...&page-id=...&board-id=...' --ac 2",
		Args:    cli.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return planecli.PlaneRun(func(c *plane.Client) error {
				return link(cmd.Context(), planecli.LifecycleIn(c, ""), args[0], args[1], ac, cmd.OutOrStdout())
			})
		},
	}
	cmd.Flags().IntVar(&ac, "ac", 0, "Number of the acceptance criterion the design belongs to (default: the whole ticket)")
	return cmd
}

func newCheckCmd() *cobra.Command {
	var worktree string
	cmd := &cobra.Command{
		Use:   "check <ticket>",
		Short: "Compare the design a ticket links with the code, and report a difference on the ticket",
		Long: "Compares the linked design tokens with the CSS custom properties (color.primary is --color-primary) and the\n" +
			"variant properties of the linked components with the props of the Svelte or React file of that name. The\n" +
			"differences are kept in one comment on the ticket, which is edited when they change. A Penpot that cannot be\n" +
			"read is a note. `chronos finish` runs the same check and is blocked by a difference only when the directive\n" +
			"`[design] drift_gate` is on.",
		Example: "dendrite chronos design check DEN-377",
		Args:    cli.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return planecli.PlaneRun(func(c *plane.Client) error {
				return check(cmd.Context(), planecli.LifecycleIn(c, worktree), args[0], cmd.OutOrStdout())
			})
		},
	}
	cmd.Flags().StringVar(&worktree, "worktree", "", "Working copy to compare (default: the current directory)")
	return cmd
}

func check(ctx context.Context, l *ticketlock.Lifecycle, ref string, out io.Writer) error {
	described, err := l.Describe(ctx, ref)
	if err != nil {
		return err
	}
	ticket := described.Ticket
	rep := driftcheck.Linked(ctx, l.Dir, ticket)
	if rep != nil {
		err = driftcheck.Report(ctx, l, ticket, rep)
	}
	if cli.Globals.JSON {
		return errors.Join(cli.WriteJSON(out, rep), err)
	}
	printReport(out, ticket, rep)
	return err
}

func printReport(out io.Writer, ticket string, rep *drift.Report) {
	switch {
	case rep == nil:
		fmt.Fprintf(out, "[i] %s links no Penpot design\n", ticket)
		return
	case len(rep.Differences) > 0:
		fmt.Fprintf(out, "[!] %s\n", rep.Summary())
	case rep.Incomplete:
		fmt.Fprintf(out, "[i] No difference found for %s, but not everything could be read\n", ticket)
	case len(rep.Notes) > 0:
		fmt.Fprintf(out, "[i] No difference found for %s, but not everything could be compared\n", ticket)
	default:
		fmt.Fprintf(out, "[✓] The design %s links and the code agree\n", ticket)
	}
	for _, n := range rep.Notes {
		fmt.Fprintf(out, "    note: %s\n", n)
	}
}

func link(ctx context.Context, l *ticketlock.Lifecycle, ref, url string, ac int, out io.Writer) error {
	target, err := penpotdesign.ParseURL(url)
	if err != nil {
		return cli.UsageErrorf("%s", err)
	}
	ticket, err := l.Describe(ctx, ref)
	if err != nil {
		return err
	}
	criterion := ""
	if ac != 0 {
		target.AC = fmt.Sprintf("AC-%d", ac)
		criterion = " [" + target.AC + "]"
		if !slices.ContainsFunc(ticket.AcceptanceCriteria, func(c string) bool { return strings.HasPrefix(c, criterion[1:]) }) {
			return cli.UsageErrorf("%s has no%s", ticket.Ticket, criterion)
		}
	}
	if err := canvas.NewPenpotUIBridge(l.Board.Client, "").LinkFrame(ticket.Ticket, target); err != nil {
		return err
	}
	kind := "board"
	if target.FrameID == "" {
		kind = "file"
	}
	to := criterion
	if to == "" {
		to = " this ticket"
	}
	if err := l.Comment(ctx, ticket.Ticket, "note", fmt.Sprintf("Penpot %s linked to%s: %s", kind, to, target.URL)); err != nil {
		return fmt.Errorf("the link is stored, but the ticket was not told: %w", err)
	}
	fmt.Fprintf(out, "[✓] Linked the Penpot %s to %s%s\n", kind, ticket.Ticket, criterion)
	return nil
}
