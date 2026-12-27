// Package design holds `dendrite cortex design`: the Penpot file of a project, and what work with it needs.
package design

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/pkg/tracker/plane"
	penpot "Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/setup"

	"github.com/spf13/cobra"
	"github.com/yasuomaidana/dendrite-mcp-hub/pkg/upstream"
)

// checkTimeout is the limit of each check of the doctor, and so nearly the longest the doctor takes.
const checkTimeout = 5 * time.Second

// NewCmd builds `cortex design`.
func NewCmd() *cobra.Command {
	cmd := cli.NewGroupCmd("design", "Connect the project to its Penpot file and check what design work needs", "")
	cmd.AddCommand(newConnectCmd(), newDoctorCmd())
	return cmd
}

func newConnectCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "connect <file-url>",
		Short: "Connect the project to the Penpot file it is built from, and check that it can be read",
		Long: "Stores the link next to the project's other Penpot relations and reads the file once. Penpot is never written\n" +
			"to, and no directive changes. A second connect replaces the first. A link to a board connects its file.",
		Example: "dendrite cortex design connect 'http://localhost:9000/#/workspace?team-id=...&file-id=...'",
		Args:    cli.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return connect(cmd.Context(), args[0], cmd.OutOrStdout())
		},
	}
}

func connect(ctx context.Context, url string, out io.Writer) error {
	if _, err := penpot.ParseURL(url); err != nil {
		return cli.UsageErrorf("%s", err)
	}
	file, err := setup.Connect(ctx, url)
	if err != nil {
		return err
	}
	if cli.Globals.JSON {
		return cli.WriteJSON(out, file)
	}
	fmt.Fprintf(out, "[✓] Connected this project to %s\n", file)
	fmt.Fprint(out, "    Next: dendrite cortex design doctor\n"+
		"    Both of these are off until you turn them on:\n"+
		"      dendrite directive set penpot.sync=true         after a merge, write the status of the code to the designs that tickets link\n"+
		"      dendrite directive set design.drift_gate=true   let a difference between design and code block chronos finish\n")
	return nil
}

func newDoctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check Penpot, the token, the connected file, the MCP tools, the hook and the test helpers, with the fix for each problem",
		Long: "Runs every check at the same time, for at most 5 seconds each, and changes nothing. A failed check ([✗], exit\n" +
			"code 1) stops design work. A warning ([!]) is an optional part that is missing, or a check that could not run\n" +
			"because of another one. The access token is never printed.",
		Example: "dendrite cortex design doctor\ndendrite cortex design doctor --json",
		Args:    cli.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root, err := plane.FindRepoRoot(".")
			if err != nil {
				root = "."
			}
			rep := setup.Doctor(cmd.Context(), setup.Options{
				Root: root, TestCommands: hasTestCommands(cmd.Root()), Canvas: upstream.OfficialPenpot().URL, Timeout: checkTimeout,
			})
			return report(rep, cmd.OutOrStdout())
		},
	}
}

func report(rep setup.Report, out io.Writer) error {
	var problem error
	if !rep.OK {
		problem = errors.New("design work is not ready: see the failed checks")
	}
	if cli.Globals.JSON {
		return errors.Join(cli.WriteJSON(out, rep), problem)
	}
	rep.WriteText(out)
	return problem
}

// hasTestCommands reports whether this dendrite has `test plan` and `test run`.
func hasTestCommands(root *cobra.Command) bool {
	for _, name := range []string{"plan", "run"} {
		if found, _, err := root.Find([]string{"test", name}); err != nil || found.Name() != name {
			return false
		}
	}
	return true
}
