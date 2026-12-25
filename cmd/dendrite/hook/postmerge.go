package hook

import (
	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/pkg/branchpolicy"
	"Dendrite/pkg/directive"
	"Dendrite/pkg/personalcontext/canvas"
	"Dendrite/pkg/statedir"
	"Dendrite/pkg/tracker/plane"
	"Dendrite/pkg/ui/penpot/backsync"
	"Dendrite/pkg/ui/penpot/rpc"
	"Dendrite/pkg/vcs"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
)

// postMergeTimeout bounds how long a merge waits for the back-sync. What is not done by then is done next time.
var postMergeTimeout = 60 * time.Second

func newPostMergeCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "post-merge",
		Short: "Git post-merge hook: show in the linked Penpot designs which UI components are implemented, and their props",
		Long: "Compares the UI components of the merged code with the Penpot files the project's tickets link, and puts a\n" +
			"marked block into the annotation of each component of the same name: the file that implements it and its\n" +
			"props. The designer's own text stays. Reformatting the code changes nothing.\n" +
			"It only shows what it would write until the project sets the directive penpot.sync to true; penpot.library\n" +
			"names the directory of the UI library. It runs on the branch finished work merges into, does nothing when\n" +
			"no design is linked, and never fails: a problem is reported and tried again after the next merge.",
		Args: cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := runPostMerge(cmd.Context(), cmd.OutOrStdout(), ".", dryRun); err != nil {
				fmt.Fprintf(cmd.OutOrStdout(), "[!] Penpot back-sync: %v\n", err)
			}
			return nil
		},
	}
	cli.AddDryRunFlag(cmd, &dryRun)
	return cmd
}

func runPostMerge(ctx context.Context, out io.Writer, dir string, dryRun bool) error {
	root, err := plane.FindRepoRoot(dir)
	if err != nil {
		return err
	}
	links, err := canvas.ProjectLinks(root)
	if err != nil || len(links) == 0 {
		return err
	}
	branch, err := vcs.NewGitGuard(root, "").CurrentBranch(ctx)
	if err != nil || branch != branchpolicy.For(root).Integration {
		return err
	}
	set, err := directive.Load(root)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, postMergeTimeout)
	defer cancel()
	rep := backsync.Run(ctx, backsync.Options{
		Root: root, Library: set.Penpot.Library, Links: links, Write: set.Penpot.Sync && !dryRun,
		StatePath: statedir.ResolveIn(root, filepath.Join(".dendrite", "penpot_sync.json")), Open: rpc.NewFromEnv,
	})
	if cli.Globals.JSON {
		return cli.WriteJSON(out, rep)
	}
	rep.WriteText(out)
	return nil
}
