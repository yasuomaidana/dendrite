// Package design holds `dendrite chronos design`: the Penpot designs attached to tickets.
package design

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/cmd/dendrite/internal/planecli"
	"Dendrite/pkg/personalcontext/canvas"
	"Dendrite/pkg/ticketlock"
	"Dendrite/pkg/tracker/plane"
	penpotdesign "Dendrite/pkg/ui/penpot/design"

	"github.com/spf13/cobra"
)

// NewCmd builds `chronos design`.
func NewCmd() *cobra.Command {
	cmd := cli.NewGroupCmd("design", "Attach Penpot designs to tickets", "")
	cmd.AddCommand(newLinkCmd())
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
