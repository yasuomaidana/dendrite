package chronos

import (
	"Dendrite/cmd/dendrite/chronos/design"
	"Dendrite/cmd/dendrite/chronos/project"
	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/cmd/dendrite/internal/planecli"
	"Dendrite/pkg/planesvc"
	"Dendrite/pkg/tracker"
	"Dendrite/pkg/tracker/dag"
	"Dendrite/pkg/tracker/plane"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

var cliTicketPrefixRegex = regexp.MustCompile(`\[?(DEN-\d+)\]?`)

// devStatusFile is the Markdown mirror of the Plane board.
const devStatusFile = "DEV_STATUS.md"

// relationTypes are the issue relations Plane accepts.
var relationTypes = []string{"blocking", "blocked_by", "relates_to", "duplicate", "start_before", "start_after", "finish_before", "finish_after"}

// newChronosCmd builds `dendrite chronos` (alias plane): Plane issue tracking, Gantt alignment and DAG scheduling.
func NewChronosCmd() *cobra.Command {
	cmd := cli.NewGroupCmd("chronos", "Sovereign issue tracking, Gantt alignment, and DAG scheduler", "boutons",
		"plane", "chronos-tracker", "pln")
	cmd.Example = "dendrite chronos next --json\n" +
		"dendrite chronos create --name \"[DEN-123] Title\" --desc-file spec.md --blocked-by DEN-100\n" +
		"dendrite chronos link DEN-123 relates_to DEN-100\n" +
		"dendrite chronos ticket set DEN-123 done\n" +
		"dendrite chronos replicate --dry-run"
	cmd.AddCommand(
		newChronosNextCmd(),
		newChronosLinkCmd(),
		newChronosUnlinkCmd(),
		newChronosRelateCmd(),
		newChronosGanttSyncCmd(),
		newChronosCreateCmd(),
		newChronosUpdateCmd(),
		newChronosIssuesCmd(),
		newChronosModulesCmd(),
		newChronosPagesCmd(),
		newChronosReplicateCmd(),
		newChronosPushCmd(),
		newChronosStatesCmd(),
		project.NewChronosProjectCmd(),
		newChronosTicketCmd(),
		newChronosRequestCmd(),
		newChronosClaimCmd(),
		newChronosCommentCmd(),
		newChronosPlanCmd(),
		newChronosHandoffCmd(),
		NewChronosFinishCmd(),
		NewChronosDecisionCmd(),
		NewChronosCommentsCmd(),
		newChronosContextCmd(),
		design.NewCmd(),
	)
	return cmd
}

func newChronosReplicateCmd() *cobra.Command {
	var file string
	var dryRun bool
	cmd := &cobra.Command{
		Use:     "replicate",
		Aliases: []string{"pull", "status", "pull-status"},
		Short:   "Rewrite DEV_STATUS.md from the Plane board",
		Args:    cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return planecli.PlaneRun(func(c *plane.Client) error {
				return runChronosReplicate(cmd.Context(), c, file, dryRun, cmd.OutOrStdout())
			})
		},
	}
	cli.AddFileFlag(cmd, &file, devStatusFile, "Status file to write")
	cli.AddDryRunFlag(cmd, &dryRun)
	return cmd
}

func runChronosReplicate(ctx context.Context, client *plane.Client, file string, dryRun bool, out io.Writer) error {
	fmt.Fprintf(out, "[+] Replicating DEV_STATUS from Plane service (%s)...\n", client.BaseURL())
	rendered, report, err := plane.ReplicateStatusFromPlane(ctx, client)
	if err != nil {
		return fmt.Errorf("replicate from Plane: %w", err)
	}
	if dryRun {
		fmt.Fprintln(out, "[+] Dry run mode: simulated replication output:")
		fmt.Fprintln(out, rendered)
	} else {
		if err := os.WriteFile(file, []byte(rendered), 0o644); err != nil {
			return fmt.Errorf("write %s: %w", file, err)
		}
		fmt.Fprintf(out, "[✓] Successfully replicated %s from Plane (Ownership: Plane Service)\n", file)
	}
	fmt.Fprintf(out, "    - Total Tickets:      %d\n", report.TotalTickets)
	fmt.Fprintf(out, "    - Completed:          %d (%.1f%%)\n", report.CompletedTickets, report.OverallProgress)
	fmt.Fprintf(out, "    - In Progress:        %d\n", report.InProgressTickets)
	fmt.Fprintf(out, "    - Queued / To Do:     %d\n", report.TodoTickets)
	fmt.Fprintf(out, "    - Active Milestone:   %s\n", report.ActiveMilestone)
	fmt.Fprintf(out, "    - Current Focus:      %s\n", report.CurrentFocus)
	fmt.Fprintf(out, "    - Sync Duration:      %v\n", report.Duration)
	return nil
}

func newChronosPushCmd() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:     "push",
		Aliases: []string{"push-status"},
		Short:   "Push DEV_STATUS.md to Plane with Gantt timelines and dependencies",
		Args:    cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return planecli.PlaneRun(func(c *plane.Client) error {
				return runChronosPush(cmd.Context(), c, file, cmd.OutOrStdout())
			})
		},
	}
	cli.AddFileFlag(cmd, &file, devStatusFile, "Status file to read")
	return cmd
}

func runChronosPush(ctx context.Context, client *plane.Client, file string, out io.Writer) error {
	fmt.Fprintf(out, "[+] Moving %s content to Plane service (%s) with Gantt timelines & dependencies...\n", file, client.BaseURL())
	content, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("read %s: %w", file, err)
	}
	report, err := plane.PushStatusToPlane(ctx, client, string(content))
	if err != nil {
		return fmt.Errorf("push dev status to Plane: %w", err)
	}
	fmt.Fprintf(out, "[✓] Completed moving DEV_STATUS to Plane in %v\n", report.Duration)
	fmt.Fprintf(out, "    - Tickets Synchronized: %d\n", report.TotalTickets)
	fmt.Fprintf(out, "    - Completed Tickets:    %d\n", report.CompletedTickets)
	fmt.Fprintf(out, "    - In Progress Tickets:  %d\n", report.InProgressTickets)
	fmt.Fprintf(out, "    - Milestones (Modules): %d\n", report.ModulesCount)
	fmt.Fprintf(out, "    - Gantt Dependencies:   %d\n", report.RelationsCount)
	fmt.Fprintf(out, "    - Roadmap Pages:        %d\n", report.PagesCount)
	fmt.Fprintf(out, "    - Overall Progress:     %.1f%%\n", report.OverallProgress)
	return nil
}

func newChronosNextCmd() *cobra.Command {
	var ticket, milestone, synapseID string
	cmd := &cobra.Command{
		Use:     "next",
		Short:   "Pick the next ticket by priority and DAG reachability",
		Args:    cli.NoArgs,
		Example: "dendrite chronos next\ndendrite chronos next --ticket DEN-123 --json\ndendrite chronos next --milestone M3",
		RunE: func(cmd *cobra.Command, args []string) error {
			return planecli.PlaneRun(func(c *plane.Client) error {
				return runChronosNext(cmd.Context(), c, ticket, milestone, synapseID, cmd.OutOrStdout())
			})
		},
	}
	cli.AddTicketFlag(cmd, &ticket, "")
	cmd.Flags().StringVarP(&milestone, "milestone", "m", "", "Only consider tickets whose name contains this milestone")
	cmd.Flags().StringVar(&synapseID, "synapse", "", "Only consider requests that peers filed through this synapse (`chronos request`)")
	return cmd
}

// planeStatusFor maps a Plane state to a tracker status by group and name.
func planeStatusFor(st plane.PlaneState) tracker.Status { return plane.StatusFor(st.Group, st.Name) }

// buildPlaneDAG loads the Plane board into a dependency graph.
func buildPlaneDAG(ctx context.Context, client *plane.Client, milestone string) (*dag.Graph, error) {
	return buildPlaneDAGFor(ctx, client, milestone, "")
}

// buildPlaneDAGFor is buildPlaneDAG limited to the requests that came in through one synapse
// (synapseID != ""), so a project shared by several synapses can work through them one at a time.
func buildPlaneDAGFor(ctx context.Context, client *plane.Client, milestone, synapseID string) (*dag.Graph, error) {
	snap, _, err := planesvc.Default().Snapshot(ctx, client, false)
	if err != nil {
		return nil, fmt.Errorf("query Plane issues: %w", err)
	}
	issues := snap.Issues

	graph := dag.NewGraph()
	uuidToID := make(map[string]string)
	for _, iss := range issues {
		if milestone != "" && !strings.Contains(strings.ToLower(iss.Name), strings.ToLower(milestone)) {
			continue
		}
		if synapseID != "" && iss.ExternalSource != requestSourcePrefix+synapseID {
			continue
		}
		id := fmt.Sprintf("DEN-%03d", iss.SequenceID)
		if m := cliTicketPrefixRegex.FindStringSubmatch(iss.Name); len(m) > 1 {
			id = m[1]
		}
		uuidToID[iss.ID] = id

		st := snap.Statuses[iss.ID]
		if st == "" {
			st = tracker.StatusTodo
		}
		prio := iss.Priority
		if prio == "" || prio == "none" {
			prio = dag.PriorityMedium
		}
		est := 5
		if iss.EstimatePoint != nil {
			est = *iss.EstimatePoint
		}
		node := &dag.Node{
			ID:             id,
			SequenceID:     iss.SequenceID,
			Title:          iss.Name,
			Status:         st,
			Priority:       prio,
			EstimatePoints: est,
		}
		if iss.StartDate != nil {
			node.StartDate = *iss.StartDate
		}
		if iss.TargetDate != nil {
			node.TargetDate = *iss.TargetDate
		}
		graph.AddNode(node)
	}

	for _, iss := range issues {
		currID := uuidToID[iss.ID]
		rels, ok := snap.Relations[iss.ID]
		if !ok {
			continue
		}
		for _, blocked := range rels.BlockedBy {
			bID := uuidToID[blocked.ID]
			if bID == "" {
				if m := cliTicketPrefixRegex.FindStringSubmatch(blocked.Name); len(m) > 1 {
					bID = m[1]
				}
			}
			if bID != "" && bID != currID {
				_ = graph.AddEdge(bID, currID)
			}
		}
	}
	_, _ = graph.GenerateGanttPlan(time.Now().Truncate(24 * time.Hour))
	return graph, nil
}

func runChronosNext(ctx context.Context, client *plane.Client, ticket, milestone, synapseID string, out io.Writer) error {
	graph, err := buildPlaneDAGFor(ctx, client, milestone, synapseID)
	if err != nil {
		return err
	}
	res, err := graph.SmartSelect(ticket)
	if err != nil {
		return fmt.Errorf("smart selection: %w", err)
	}
	if cli.Globals.JSON {
		return cli.WriteJSON(out, res)
	}

	fmt.Fprintln(out, "[+] Smart Ticket Prioritization & DAG Reachability (Source: Plane v2)")
	t := res.SelectedTicket
	fmt.Fprintf(out, "    * Selected Ticket:    %s\n", t.ID)
	fmt.Fprintf(out, "    * Title:              %s\n", t.Title)
	fmt.Fprintf(out, "    * Priority:           %s (Base Score: %.0f, Total Score: %.1f)\n",
		strings.ToUpper(t.Priority), t.PriorityScore, res.TotalScore)
	fmt.Fprintf(out, "    * Operational Status: %s\n", t.Status)
	if res.IsActive {
		fmt.Fprintln(out, "    * Active State:       ALREADY IN PROGRESS")
	}
	if res.IsBlocked {
		fmt.Fprintf(out, "    * Blocker Warning:    BLOCKED by unresolved prerequisites: %s\n", strings.Join(res.BlockingTickets, ", "))
	} else {
		fmt.Fprintln(out, "    * Dependency Status:  UNBLOCKED (all prerequisites satisfied)")
	}
	if len(res.UnblockedDownstream) > 0 {
		fmt.Fprintf(out, "    * Downstream Impact:  Unblocks %d dependent tickets: %s\n",
			len(res.UnblockedDownstream), strings.Join(res.UnblockedDownstream, ", "))
	}
	if t.StartDate != "" && t.TargetDate != "" {
		fmt.Fprintf(out, "    * Gantt Schedule:     %s -> %s\n", t.StartDate, t.TargetDate)
	}
	fmt.Fprintf(out, "    * Decision Reason:    %s\n", res.Reason)
	return nil
}

func newChronosLinkCmd() *cobra.Command {
	return newRelationCmd("link", "Add one relation between two tickets", "dendrite chronos link DEN-123 blocked_by DEN-100\ndendrite chronos link DEN-123 relates_to DEN-950", runChronosLink)
}

func newChronosUnlinkCmd() *cobra.Command {
	return newRelationCmd("unlink", "Remove one relation between two tickets", "dendrite chronos unlink DEN-123 blocked_by DEN-100\ndendrite chronos unlink DEN-123 relates_to DEN-950", runChronosUnlink)
}

// newRelationCmd builds `link` and `unlink`: one relation between two tickets, added or removed by run.
func newRelationCmd(verb, short, example string, run func(context.Context, *plane.Client, string, string, string, io.Writer) error) *cobra.Command {
	return &cobra.Command{
		Use:       verb + " <ticket-a> <relation> <ticket-b>",
		Short:     short + " (" + strings.Join(relationTypes, ", ") + ")",
		Args:      cli.ExactArgs(3),
		ValidArgs: relationTypes,
		Example:   example,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !slices.Contains(relationTypes, args[1]) {
				return cli.UsageErrorf("unknown relation %q: use %s", args[1], strings.Join(relationTypes, ", "))
			}
			return planecli.PlaneRun(func(c *plane.Client) error {
				return run(cmd.Context(), c, args[0], args[1], args[2], cmd.OutOrStdout())
			})
		},
	}
}

func runChronosLink(ctx context.Context, client *plane.Client, a, rel, b string, out io.Writer) error {
	uA, err := resolvePlaneTicketUUID(ctx, client, a)
	if err != nil {
		return err
	}
	uB, err := resolvePlaneTicketUUID(ctx, client, b)
	if err != nil {
		return err
	}
	if err := client.AddIssueRelation(ctx, uA, rel, []string{uB}); err != nil {
		return fmt.Errorf("link issues in Plane: %w", err)
	}
	fmt.Fprintf(out, "[✓] Successfully linked %s -> %s (%s) for Plane Gantt dependency view\n", a, b, rel)
	return nil
}

// runChronosUnlink removes the relation rel between a and b (the reverse of runChronosLink).
func runChronosUnlink(ctx context.Context, client *plane.Client, a, rel, b string, out io.Writer) error {
	uA, err := resolvePlaneTicketUUID(ctx, client, a)
	if err != nil {
		return err
	}
	uB, err := resolvePlaneTicketUUID(ctx, client, b)
	if err != nil {
		return err
	}
	if err := client.RemoveIssueRelation(ctx, uA, rel, uB); err != nil {
		return fmt.Errorf("unlink issues in Plane: %w", err)
	}
	fmt.Fprintf(out, "[✓] Removed the %s relation from %s to %s\n", rel, a, b)
	return nil
}

type chronosRelateOptions struct {
	Ticket     string
	Priority   string
	BlockedBy  []string
	Blocking   []string
	RelatesTo  []string
	Reason     string
	StartDate  string
	TargetDate string
}

func newChronosRelateCmd() *cobra.Command {
	var o chronosRelateOptions
	cmd := &cobra.Command{
		Use:     "relate",
		Short:   "Set a ticket's priority and dates and add several relations at once",
		Args:    cli.NoArgs,
		Example: "dendrite chronos relate --ticket DEN-123 --priority high --blocked-by DEN-100,DEN-101 --relates-to DEN-950",
		RunE: func(cmd *cobra.Command, args []string) error {
			o.Priority = strings.ToLower(o.Priority)
			return planecli.PlaneRun(func(c *plane.Client) error {
				return runChronosRelate(cmd.Context(), c, o, cmd.OutOrStdout())
			})
		},
	}
	cli.AddTicketFlag(cmd, &o.Ticket, "")
	cli.RequireFlags(cmd, "ticket")
	f := cmd.Flags()
	f.StringVarP(&o.Priority, "priority", "p", "", "New priority (urgent, high, medium, low, none)")
	f.StringSliceVarP(&o.BlockedBy, "blocked-by", "b", nil, "Tickets that block this one (comma-separated)")
	f.StringSliceVar(&o.Blocking, "blocking", nil, "Tickets this one blocks (comma-separated)")
	f.StringSliceVarP(&o.RelatesTo, "relates-to", "r", nil, "Related tickets (comma-separated)")
	f.StringVar(&o.Reason, "reason", "", "Why the relations exist (echoed for the record)")
	f.StringVarP(&o.StartDate, "start", "s", "", "Start date (YYYY-MM-DD)")
	f.StringVar(&o.TargetDate, "target", "", "Target date (YYYY-MM-DD)")
	return cmd
}

func runChronosRelate(ctx context.Context, client *plane.Client, o chronosRelateOptions, out io.Writer) error {
	uTarget, err := resolvePlaneTicketUUID(ctx, client, o.Ticket)
	if err != nil {
		return fmt.Errorf("resolve ticket %s: %w", o.Ticket, err)
	}

	var errs []error
	if o.Priority != "" || o.StartDate != "" || o.TargetDate != "" {
		req := plane.UpdateIssueRequest{Priority: o.Priority}
		if o.StartDate != "" {
			req.StartDate = &o.StartDate
		}
		if o.TargetDate != "" {
			req.TargetDate = &o.TargetDate
		}
		if _, err := planesvc.Default().UpdateIssue(ctx, client, uTarget, req); err != nil {
			errs = append(errs, fmt.Errorf("update ticket metadata: %w", err))
		} else {
			fmt.Fprintf(out, "[✓] Updated ticket %s metadata (Priority: %s)\n", o.Ticket, strings.ToUpper(o.Priority))
		}
	}

	for _, group := range []struct {
		rel string
		ids []string
	}{{"blocked_by", o.BlockedBy}, {"blocking", o.Blocking}, {"relates_to", o.RelatesTo}} {
		for _, id := range group.ids {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			u, err := resolvePlaneTicketUUID(ctx, client, id)
			if err == nil {
				err = client.AddIssueRelation(ctx, uTarget, group.rel, []string{u})
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("link %s %s: %w", group.rel, id, err))
				continue
			}
			fmt.Fprintf(out, "[✓] Linked: %s %s %s\n", o.Ticket, group.rel, id)
		}
	}

	if o.Reason != "" {
		fmt.Fprintf(out, "    * Stored context: %s\n", o.Reason)
	}
	return errors.Join(errs...)
}

func newChronosGanttSyncCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "gantt-sync",
		Short: "Align milestone dates, ticket schedules and dependency arrows on the Plane Gantt view",
		Args:  cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return planecli.PlaneRun(func(c *plane.Client) error {
				return runChronosGanttSync(cmd.Context(), c, cmd.OutOrStdout())
			})
		},
	}
}

func runChronosGanttSync(ctx context.Context, client *plane.Client, out io.Writer) error {
	fmt.Fprintln(out, "[+] Synchronizing Plane Gantt timelines, milestone dates, and dependency arrows...")
	rep, err := plane.SyncPlaneGanttAndRelations(ctx, client)
	if err != nil {
		return fmt.Errorf("gantt synchronization: %w", err)
	}
	fmt.Fprintf(out, "[✓] Plane Gantt schedule & dependency relations synchronized in %v:\n", rep.Duration)
	fmt.Fprintf(out, "    - Milestones Scheduled:  %d (Total: %d)\n", rep.UpdatedModules, rep.TotalModules)
	fmt.Fprintf(out, "    - Tickets Scheduled:     %d (Total: %d)\n", rep.UpdatedTickets, rep.TotalTickets)
	fmt.Fprintf(out, "    - Dependency Arrows:     %d\n", rep.RelationsCreated)
	fmt.Fprintf(out, "    - Live Gantt View URL:   %s/dendrite-ws/projects/%s/issues/ (Layout: Gantt)\n", client.BaseURL(), client.ProjectID())
	return nil
}
