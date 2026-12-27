package testintel

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/cmd/dendrite/internal/planecli"
	"Dendrite/pkg/testintel/bind"
	"Dendrite/pkg/testintel/models"
	"Dendrite/pkg/tracker/plane"

	"github.com/spf13/cobra"
)

// NewPlanCmd builds `dendrite test plan`: typed steps for a test description, each bound to an existing helper
// or to the helper to write.
func NewPlanCmd() *cobra.Command {
	var (
		opts models.Options
		root string
		lang string
		note string
	)
	cmd := &cobra.Command{
		Use:   "plan <description>",
		Short: "Plan a test: break a description into steps and bind each to an existing helper or a new one",
		Long: "Stage 1 breaks the description into given/when/then steps with the model fallback ladder\n" +
			"(see `dendrite test models`). Stage 2 binds each step to a helper of the project's indexed test\n" +
			"namespaces through the dendrite-rag sidecar: REUSE names the helper to import, CREATE_NEW the\n" +
			"helper to write. A match is a suggestion: open the helper before you reuse it. Fill the\n" +
			"namespaces first with `dendrite test index`.",
		Example: "dendrite test plan --comment DEN-123 --lang go \"an expired token is refused\"\n" +
			"dendrite test plan \"user logs in and sees the dashboard\"\n" +
			"dendrite test plan --lang go --root ../service \"create an order and list it\"\n" +
			"dendrite test plan --offline --json \"Given a user, when they log in, then they see the dashboard\"",
		Args: cli.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			plan := bind.PlanOptions{Bind: bind.Options{Root: root, Lang: lang, Cache: bind.DefaultCache()}}
			plan.Decompose.Models = opts
			result, err := bind.Plan(cmd.Context(), args[0], plan)
			if err != nil {
				return err
			}
			if err := printPlan(cmd.OutOrStdout(), result); err != nil || note == "" {
				return err
			}
			return commentPlan(cmd.Context(), cmd.ErrOrStderr(), note, result)
		},
	}
	cmd.Flags().StringVar(&root, "root", ".", "Project whose test helpers are searched")
	cmd.Flags().StringVar(&lang, "lang", "", "Language of new helpers: go, rust or ts (default ts)")
	cmd.Flags().BoolVar(&opts.Offline, "offline", false, "Never use gateway models")
	cmd.Flags().BoolVar(&opts.NoLocal, "no-local", false, "Skip local models")
	cmd.Flags().StringVar(&note, "comment", "", "Ticket to post the plan and its reuse rate on")
	return cmd
}

// commentPlan posts the plan as a note on a ticket, so the reuse rate of real tests is on record.
func commentPlan(ctx context.Context, status io.Writer, ticket string, result bind.PlanResult) error {
	var table strings.Builder
	_ = writePlan(&table, result) // a strings.Builder never fails
	body := fmt.Sprintf("dendrite test plan %q\n%s", result.Description, table.String())
	return planecli.PlaneRun(func(c *plane.Client) error {
		if err := planecli.LifecycleIn(c, "").Comment(ctx, ticket, "note", body); err != nil {
			return err
		}
		_, err := fmt.Fprintf(status, "[✓] Posted the plan on %s\n", ticket)
		return err
	})
}

func printPlan(out io.Writer, result bind.PlanResult) error {
	if cli.Globals.JSON {
		return cli.WriteJSON(out, result)
	}
	return writePlan(out, result)
}

func writePlan(out io.Writer, result bind.PlanResult) error {
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "STEP\tDECISION\tHELPER\tCONFIDENCE\t")
	for _, b := range result.Binding.Bindings {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%.2f\t\n", b.Step, b.Decision, helperOf(b), b.Confidence)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(out, "steps by %s (%s); reuse rate %.0f%%\n", result.Steps.ModelUsed, result.Steps.Rung, 100*result.ReuseRate)
	if result.Steps.Degraded {
		fmt.Fprintln(out, "DEGRADED (generate): the rule-based splitter wrote the steps")
	}
	if result.Binding.Degraded {
		fmt.Fprintf(out, "DEGRADED (bind): %s\n", result.Binding.Reason)
	}
	if !slices.ContainsFunc(result.Binding.Bindings, func(b bind.Binding) bool { return len(b.Candidates) > 0 }) {
		fmt.Fprintln(out, "no step has a candidate: if this project was never indexed, run `dendrite test index` in it first")
	}
	return nil
}

// helperOf is what to use for a binding: the helper to import, or the helper to write.
func helperOf(b bind.Binding) string {
	if b.Decision == bind.Reuse {
		c := b.Candidates[0]
		return fmt.Sprintf("%s (%s, %s:%d)", c.Symbol, c.ImportPath, c.File, c.LineStart)
	}
	s := b.Suggestion
	return strings.TrimSpace(fmt.Sprintf("new %s %s in %s", s.Kind, s.Name, s.Path))
}
