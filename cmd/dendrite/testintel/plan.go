package testintel

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/pkg/testintel/bind"
	"Dendrite/pkg/testintel/models"

	"github.com/spf13/cobra"
)

// NewPlanCmd builds `dendrite test plan`: typed steps for a test description, each bound to an existing helper
// or to the helper to write.
func NewPlanCmd() *cobra.Command {
	var (
		opts models.Options
		root string
		lang string
	)
	cmd := &cobra.Command{
		Use:   "plan <description>",
		Short: "Plan a test: break a description into steps and bind each to an existing helper or a new one",
		Long: "Stage 1 breaks the description into given/when/then steps with the model fallback ladder\n" +
			"(see `dendrite test models`). Stage 2 binds each step to a helper of the project's indexed test\n" +
			"namespaces through the dendrite-rag sidecar: REUSE names the helper to import, CREATE_NEW the\n" +
			"helper to write. Reuse the REUSE helpers; write helpers only for CREATE_NEW.",
		Example: "dendrite test plan \"user logs in and sees the dashboard\"\n" +
			"dendrite test plan --lang go --root ../service \"create an order and list it\"\n" +
			"dendrite test plan --offline --json \"Given a user, when they log in, then they see the dashboard\"",
		Args: cli.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			plan := bind.PlanOptions{Bind: bind.Options{Root: root, Lang: lang, Cache: bind.DefaultCache()}}
			plan.Decompose.Models = opts
			return runPlan(cmd.Context(), cmd.OutOrStdout(), args[0], plan)
		},
	}
	cmd.Flags().StringVar(&root, "root", ".", "Project whose test helpers are searched")
	cmd.Flags().StringVar(&lang, "lang", "", "Language of new helpers: go, rust or ts (default ts)")
	cmd.Flags().BoolVar(&opts.Offline, "offline", false, "Never use gateway models")
	cmd.Flags().BoolVar(&opts.NoLocal, "no-local", false, "Skip local models")
	return cmd
}

func runPlan(ctx context.Context, out io.Writer, description string, opts bind.PlanOptions) error {
	result, err := bind.Plan(ctx, description, opts)
	if err != nil {
		return err
	}
	if cli.Globals.JSON {
		return cli.WriteJSON(out, result)
	}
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
