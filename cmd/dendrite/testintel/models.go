// Package testintel holds the Test Intelligence commands (DEN-951), which hang under
// `dendrite reflex` (alias `dendrite test`).
package testintel

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/pkg/dotenv"
	"Dendrite/pkg/projectid"
	"Dendrite/pkg/testintel/models"

	"github.com/spf13/cobra"
)

// ladderView is the ladder of one capability, as `dendrite test models --json` prints it.
type ladderView struct {
	Capability models.Capability  `json:"capability"`
	Candidates []models.Candidate `json:"candidates"`
	Degraded   bool               `json:"degraded"`
}

// NewModelsCmd builds `dendrite test models`: the fallback ladder of every capability.
func NewModelsCmd() *cobra.Command {
	var opts models.Options
	cmd := &cobra.Command{
		Use:   "models",
		Short: "Show which model serves each Test Intelligence capability: local, gateway, then degraded",
		Long: "Each capability (generate, embed, rerank) tries a local model first, then the paid models the\n" +
			"LiteLLM gateway serves (cheapest first, skipping providers cooling down), then a degraded mode\n" +
			"that calls no model. --offline forbids the gateway; --no-local skips local models.",
		Example: "dendrite test models\ndendrite test models --offline\ndendrite test models --no-local --json",
		Args:    cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			home, _ := projectid.HomeDir()
			opts.Key = dotenv.Lookup(home, "LITELLM_MASTER_KEY")
			return runModels(cmd.Context(), cmd.OutOrStdout(), opts)
		},
	}
	cmd.Flags().BoolVar(&opts.Offline, "offline", false, "Never use gateway models")
	cmd.Flags().BoolVar(&opts.NoLocal, "no-local", false, "Skip local models")
	return cmd
}

func runModels(ctx context.Context, out io.Writer, opts models.Options) error {
	var views []ladderView
	for _, c := range models.Capabilities {
		cands := models.Resolve(ctx, c, opts)
		views = append(views, ladderView{Capability: c, Candidates: cands, Degraded: cands[0].Rung == models.RungDegraded})
	}
	if cli.Globals.JSON {
		return cli.WriteJSON(out, views)
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "CAPABILITY\tRUNG\tMODEL\tENGINE\tCOST\t")
	for _, v := range views {
		for _, r := range []models.Rung{models.RungLocal, models.RungGateway, models.RungDegraded} {
			writeRung(tw, v, r, opts)
		}
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	for _, v := range views {
		if v.Degraded {
			fmt.Fprintf(out, "DEGRADED (%s): no model is allowed and reachable, the no-LLM fallback answers\n", v.Capability)
		}
	}
	return nil
}

// writeRung prints the candidates of one rung, or why it has none.
func writeRung(tw io.Writer, v ladderView, r models.Rung, opts models.Options) {
	found := false
	for _, c := range v.Candidates {
		if c.Rung == r {
			found = true
			fmt.Fprintf(tw, "%s\t✓ %s\t%s\t%s\t%s\t\n", v.Capability, r, c.Model, c.Engine, c.CostClass)
		}
	}
	if found {
		return
	}
	reason := "none reachable"
	if (r == models.RungLocal && opts.NoLocal) || (r == models.RungGateway && opts.Offline) {
		reason = "skipped"
	}
	fmt.Fprintf(tw, "%s\t✗ %s\t(%s)\t\t\t\n", v.Capability, r, reason)
}
