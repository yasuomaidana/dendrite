package testintel

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"text/tabwriter"

	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/sidecar"
	"Dendrite/pkg/testintel/bind"
	"Dendrite/pkg/testintel/index"

	"github.com/spf13/cobra"
)

// NewIndexCmd builds `dendrite test index`: it fills the test namespaces that `dendrite test plan` searches.
func NewIndexCmd() *cobra.Command {
	var extra []string
	cmd := &cobra.Command{
		Use:   "index",
		Short: "Index the test helpers, specs and fixtures of this project and its synapse peers",
		Long: "Extracts the test helpers, specs and end-to-end fixtures of Go, Rust and TypeScript files with\n" +
			"the dendrite-core sidecar and stores them in each project's dendrite-rag index, replacing the\n" +
			"ones stored before. `dendrite test plan` binds steps to them and\n" +
			"`dendrite rag search --corpus test_helpers` searches them.",
		Example: "dendrite test index\ndendrite test index --repos ../service,../web-app --json",
		Args:    cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			core := coreclient.New(sidecar.DefaultLocator())
			defer core.Close()
			return runIndex(cmd.Context(), cmd.OutOrStdout(), index.Indexer{Core: core, Cache: bind.DefaultCache()}, reposToIndex(".", extra))
		},
	}
	cmd.Flags().StringSliceVar(&extra, "repos", nil, "More projects to index, by path")
	return cmd
}

// reposToIndex lists the project at dir, its synapse peers and the extra paths, each checkout once: the
// project first, so a run that is cut short has done the most useful part.
func reposToIndex(dir string, extra []string) []index.Repo {
	names := map[string]string{} // by checkout
	known := knownRepos(dir)
	for name, root := range known {
		names[root] = name
	}
	if self, ok := known[selfRepo]; ok {
		names[self] = filepath.Base(self) // selfRepo is only the gold set's name for it
	}
	for _, path := range extra {
		root, _ := filepath.Abs(path)
		if names[root] == "" {
			names[root] = filepath.Base(root)
		}
	}
	repos := make([]index.Repo, 0, len(names))
	for root, name := range names {
		repos = append(repos, index.Repo{Name: name, Root: root})
	}
	sort.Slice(repos, func(i, j int) bool {
		if a, b := repos[i].Root == known[selfRepo], repos[j].Root == known[selfRepo]; a != b {
			return a
		}
		return repos[i].Name < repos[j].Name
	})
	return repos
}

// runIndex indexes one repository after the other, so one set of models is in memory, and fails at the end when
// any repository failed.
func runIndex(ctx context.Context, out io.Writer, ix index.Indexer, repos []index.Repo) error {
	if len(repos) == 0 {
		return cli.UsageErrorf("not inside a repository: pass --repos <path>")
	}
	reports, failed := make([]index.Report, 0, len(repos)), 0
	for _, repo := range repos {
		r := ix.Index(ctx, repo)
		if r.Error != "" {
			failed++
		}
		reports = append(reports, r)
	}
	if err := printIndex(out, reports); err != nil {
		return err
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d projects were not indexed", failed, len(repos))
	}
	return nil
}

func printIndex(out io.Writer, reports []index.Report) error {
	if cli.Globals.JSON {
		return cli.WriteJSON(out, reports)
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "PROJECT\tHELPERS\tSPECS\tFIXTURES\tFILES\tUNREADABLE\tEMBEDDER\tTIME\t")
	for _, r := range reports {
		n := r.Namespaces
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\t%d\t%s\t%.1fs\t\n", r.Name, n[index.Helpers], n[index.Specs], n[index.Fixtures], r.Files, r.Refused, r.Embedder, float64(r.MS)/1000)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	for _, r := range reports {
		if r.Error != "" {
			fmt.Fprintf(out, "[-] %s: %s\n", r.Name, r.Error)
		}
	}
	return nil
}
