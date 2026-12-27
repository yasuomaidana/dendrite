package knowledge

import (
	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/pkg/projectid"
	"Dendrite/pkg/rag"
	"Dendrite/pkg/synapse"
	"Dendrite/pkg/synapsesearch"
	testindex "Dendrite/pkg/testintel/index"
	"Dendrite/pkg/ticketindex"
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// newRagCmd builds `dendrite rag`: direct orchestration of the dendrite-rag retrieval sidecar.
func NewRagCmd() *cobra.Command {
	cmd := cli.NewGroupCmd("rag", "Code & documentation retrieval sidecar orchestration (dendrite-rag)", "cortex",
		"retrieval", "retriever")
	cmd.AddCommand(
		newRagIndexCmd(),
		newRagSearchCmd(),
		newRagContextCmd(),
		newRagShowCmd(),
		newRagStatusCmd(),
		newRagSettingsCmd(),
		newRagEmbeddersCmd(),
		newRagSymbolsCmd(),
		newRagGrepCmd(),
		newRagHistoryCmd(),
		newRagGraphCmd(),
		newRagSyncCmd(),
		newRagPullCmd(),
		newRagPushCmd(),
		newRagPurgeCmd(),
	)
	return cmd
}

func newRagIndexCmd() *cobra.Command {
	var project, focus string
	var full bool
	var embedBudgetMS int64
	var embedBudgetTokens int
	cmd := &cobra.Command{
		Use:   "index",
		Short: "Index project incrementally or from scratch with --full",
		Args:  cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			rep, err := rag.NewRetriever().Index(cmd.Context(), project, rag.IndexOptions{
				Full:              full,
				EmbedBudgetMS:     embedBudgetMS,
				EmbedBudgetTokens: embedBudgetTokens,
				Focus:             focus,
			})
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if cli.Globals.JSON {
				return cli.WriteJSON(out, rep)
			}
			fmt.Fprintf(out, "[✓] Indexed %s in %d ms (walk: %d ms, embed: %d ms)\n", project, rep.DurationMS, rep.WalkMS, rep.EmbedMS)
			fmt.Fprintf(out, "    Files: %d scanned, %d changed, %d removed\n", rep.FilesScanned, rep.FilesChanged, rep.FilesRemoved)
			fmt.Fprintf(out, "    Chunks: %d added, %d removed, %d embedded (%d pending)\n", rep.ChunksAdded, rep.ChunksRemoved, rep.Embedded, rep.EmbedPending)
			if rep.BudgetTokensRemaining != nil {
				fmt.Fprintf(out, "    Tokens: %d spent, %d remaining in budget\n", rep.EmbedTokens, *rep.BudgetTokensRemaining)
			}
			if rep.EmbedError != "" {
				fmt.Fprintf(out, "    [!] Embed error: %s\n", rep.EmbedError)
			}
			return nil
		},
	}
	cli.AddProjectFlag(cmd, &project, ".", "Project directory to index")
	cmd.Flags().BoolVar(&full, "full", false, "Force full re-indexing")
	cmd.Flags().Int64Var(&embedBudgetMS, "embed-budget-ms", 0, "Stop embedding after this many milliseconds")
	cmd.Flags().IntVar(&embedBudgetTokens, "embed-budget-tokens", 0, "Stop embedding after this many tokens")
	cmd.Flags().StringVar(&focus, "focus", "", "Under a budget, prioritize embedding chunks this question matches")
	return cmd
}

func newRagSearchCmd() *cobra.Command {
	var project, corpus, scope, synapseID string
	var topK int
	var minScore float64
	cmd := &cobra.Command{
		Use:   "search <query...>",
		Short: "Hybrid search over the project index (or, with --scope synapse, every project of a synapse)",
		Args:  cli.MinArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := strings.Join(args, " ")
			if testindex.IsNamespace(corpus) && !cmd.Flags().Changed("scope") {
				scope = testScope(cmd.OutOrStdout(), project, synapseID)
			}
			switch strings.ToLower(scope) {
			case "", "project":
			case "synapse":
				return runSynapseSearch(cmd.Context(), cmd.OutOrStdout(), project, synapseID, query, topK, corpus)
			default:
				return cli.UsageErrorf("invalid --scope %q: use project or synapse", scope)
			}
			res, err := searchProject(cmd.Context(), project, query, rag.SearchOptions{TopK: topK, MinScore: float32(minScore), Corpus: corpus})
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if cli.Globals.JSON {
				return cli.WriteJSON(out, res)
			}
			fmt.Fprintf(out, "[✓] Hits for %q (%d chunks, %s):\n", query, len(res.Chunks), res.IndexStatus)
			for i, c := range res.Chunks {
				scope := ""
				if c.Heading != "" {
					scope = "  " + c.Heading
				}
				fmt.Fprintf(out, "%2d. [%.4f] %s:%d-%d%s\n", i+1, c.Score, c.FilePath, c.LineStart, c.LineEnd, scope)
			}
			return nil
		},
	}
	cli.AddProjectFlag(cmd, &project, ".", "Project directory to search")
	cmd.Flags().IntVarP(&topK, "top-k", "k", 10, "Maximum number of hits")
	cmd.Flags().StringVar(&corpus, "corpus", "all", "Corpus filter: all, code, docs, tickets (the rendered Plane tickets), or "+
		"test_helpers, test_specs, e2e_fixtures (filled by dendrite test index; searched in the whole synapse unless --scope is given)")
	cmd.Flags().Float64Var(&minScore, "min-score", 0, "Minimum relevance score filter")
	cmd.Flags().StringVar(&scope, "scope", "project", "project (this directory) or synapse (every member of a synapse, merged by rank)")
	cmd.Flags().StringVar(&synapseID, "synapse", "", "With --scope synapse: the synapse to search (default: the one containing this project)")
	return cmd
}

// searchProject searches one project's index: a test namespace, the rendered tickets, or the code and docs.
func searchProject(ctx context.Context, project, query string, opts rag.SearchOptions) (rag.Retrieval, error) {
	if testindex.IsNamespace(opts.Corpus) {
		chunks, err := searchTests(ctx, project, query, opts.TopK, opts.Corpus)
		return rag.Retrieval{Chunks: chunks, IndexStatus: opts.Corpus}, err
	}
	project, corpus, err := ticketindex.Resolve(ctx, project, opts.Corpus)
	if err != nil {
		return rag.Retrieval{}, err
	}
	opts.Corpus = corpus
	return rag.NewRetriever().Retrieve(ctx, project, query, opts, false)
}

// searchTests is testindex.Search for one member of a synapse; a member without a hit is named, because it may
// never have been indexed.
func searchTests(ctx context.Context, dir, query string, topK int, namespace string) ([]rag.Chunk, error) {
	hits, err := testindex.Search(ctx, dir, query, topK, namespace)
	if err == nil && len(hits) == 0 {
		err = fmt.Errorf("nothing found in %s (fill it with `dendrite test index`)", namespace)
	}
	return hits, err
}

// testScope is where a test namespace is searched by default: the project's synapse, or the project alone when
// it has none to pick.
func testScope(out io.Writer, project, synapseID string) string {
	if _, err := pickSynapse(project, synapseID); err != nil && synapseID == "" {
		if !cli.Globals.JSON {
			fmt.Fprintf(out, "[i] Searching this project only: %v\n", err)
		}
		return "project"
	}
	return "synapse"
}

func newRagContextCmd() *cobra.Command {
	var project, corpus, detail string
	var budget int
	var docsShare float64
	cmd := &cobra.Command{
		Use:   "context <query...>",
		Short: "Generate a token-budgeted prompt context pack",
		Args:  cli.MinArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := strings.Join(args, " ")
			var dsPtr *float64
			if cmd.Flags().Changed("docs-share") {
				dsPtr = &docsShare
			}
			ctxProject, ctxCorpus, rerr := ticketindex.Resolve(cmd.Context(), project, corpus)
			if rerr != nil {
				return rerr
			}
			res, err := rag.NewRetriever().ContextWith(cmd.Context(), ctxProject, query, budget, rag.ContextOptions{
				Corpus:    ctxCorpus,
				Detail:    detail,
				DocsShare: dsPtr,
			}, false)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if cli.Globals.JSON {
				return cli.WriteJSON(out, res)
			}
			if res.Abstained {
				fmt.Fprintln(out, "[!] Abstained: no project context met the reranker relevance threshold.")
				return nil
			}
			fmt.Fprintf(out, "[✓] Context pack: ~%d tokens across %d spans\n", res.Tokens, len(res.Chunks))
			for i, c := range res.Chunks {
				tag := ""
				if c.Outline {
					tag = " [outline]"
				}
				fmt.Fprintf(out, "--- Span %d: %s:%d-%d%s ---\n%s\n", i+1, c.FilePath, c.LineStart, c.LineEnd, tag, c.Content)
			}
			return nil
		},
	}
	cli.AddProjectFlag(cmd, &project, ".", "Project directory")
	cmd.Flags().IntVar(&budget, "budget", 2500, "Estimated token budget")
	cmd.Flags().StringVar(&corpus, "corpus", "all", "Corpus: all, code, docs, or tickets (the rendered Plane tickets)")
	cmd.Flags().StringVar(&detail, "detail", "auto", "Detail level: auto, full, or map")
	cmd.Flags().Float64Var(&docsShare, "docs-share", 0.2, "Share of budget kept for documentation")
	return cmd
}

func newRagShowCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "show <chunk_id...>",
		Short: "Display the full content of chunk IDs",
		Args:  cli.MinArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			chunks, err := rag.NewRetriever().Show(cmd.Context(), project, args)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if cli.Globals.JSON {
				return cli.WriteJSON(out, chunks)
			}
			for _, c := range chunks {
				fmt.Fprintf(out, "=== %s (%s:%d-%d) ===\n%s\n", c.ID, c.FilePath, c.LineStart, c.LineEnd, c.Content)
			}
			return nil
		},
	}
	cli.AddProjectFlag(cmd, &project, ".", "Project directory")
	return cmd
}

func newRagStatusCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Display RAG index metrics, coverage, and warnings",
		Args:  cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := rag.NewRetriever().Status(cmd.Context(), project)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if cli.Globals.JSON {
				return cli.WriteJSON(out, st)
			}
			cov := 100.0
			if st.EmbedCoverage != nil {
				cov = *st.EmbedCoverage * 100.0
			}
			fmt.Fprintf(out, "[+] RAG Status for %s:\n", project)
			fmt.Fprintf(out, "    Files:         %d\n", st.Files)
			fmt.Fprintf(out, "    Chunks:        %d\n", st.Chunks)
			fmt.Fprintf(out, "    Vectors:       %d (%.1f%% coverage)\n", st.Vectors, cov)
			fmt.Fprintf(out, "    Embed Model:   %s\n", st.EmbedModel)
			if st.LastIndexed != nil {
				fmt.Fprintf(out, "    Last Indexed:  %s\n", time.Unix(*st.LastIndexed, 0).Format(time.RFC3339))
			}
			for _, w := range st.Warnings {
				fmt.Fprintf(out, "    [!] Warning:   %s\n", w)
			}
			return nil
		},
	}
	cli.AddProjectFlag(cmd, &project, ".", "Project directory")
	return cmd
}

func newRagSettingsCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "settings",
		Short: "Inspect the resolved .dendrite/rag.toml settings and env overrides",
		Args:  cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := rag.NewRetriever().Settings(cmd.Context(), project)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			return cli.WriteJSON(out, s)
		},
	}
	cli.AddProjectFlag(cmd, &project, ".", "Project directory")
	return cmd
}

func newRagEmbeddersCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "embedders",
		Short: "List compiled and available embedding backends in dendrite-rag",
		Args:  cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			backends, err := rag.NewRetriever().Embedders(cmd.Context())
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if cli.Globals.JSON {
				return cli.WriteJSON(out, backends)
			}
			fmt.Fprintf(out, "%-10s %-13s %-34s %s\n", "BACKEND", "STATUS", "DEFAULT MODEL", "DESCRIPTION")
			for _, b := range backends {
				status := "not compiled"
				if b.Compiled {
					status = "available"
				}
				model := "-"
				if b.DefaultModel != nil {
					model = *b.DefaultModel
				}
				fmt.Fprintf(out, "%-10s %-13s %-34s %s\n", b.Backend, status, model, b.Description)
			}
			return nil
		},
	}
	return cmd
}

func newRagPurgeCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "purge",
		Short: "Delete local RAG index for project",
		Args:  cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rag.NewRetriever().Purge(cmd.Context(), project); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "[✓] Purged RAG index for %s\n", project)
			return nil
		},
	}
	cli.AddProjectFlag(cmd, &project, ".", "Project directory")
	return cmd
}

// runSynapseSearch searches every member of a synapse and prints the merged hits.
func runSynapseSearch(ctx context.Context, out io.Writer, project, synapseID, query string, topK int, corpus string) error {
	syn, err := pickSynapse(project, synapseID)
	if err != nil {
		return err
	}
	if corpus == "all" || corpus == "" {
		corpus = ""
	}
	var search synapsesearch.Searcher
	if testindex.IsNamespace(corpus) {
		search = searchTests
	}
	hits, notes, err := synapsesearch.Search(ctx, syn, query, synapsesearch.Options{TopK: topK, Corpus: corpus}, search)
	if err != nil {
		return err
	}
	if cli.Globals.JSON {
		return cli.WriteJSON(out, map[string]any{"synapse": syn.ID, "hits": hits, "skipped_members": notes})
	}
	fmt.Fprintf(out, "[✓] Hits for %q across synapse %s (%d members, %d hits):\n", query, syn.ID, len(syn.Members), len(hits))
	for i, h := range hits {
		scope := ""
		if h.Heading != "" {
			scope = "  " + h.Heading
		}
		fmt.Fprintf(out, "%2d. %-12s %s:%d-%d%s\n", i+1, h.Member, h.Path, h.LineStart, h.LineEnd, scope)
	}
	for _, n := range notes {
		fmt.Fprintf(out, "[i] %s skipped: %s\n", n.Member, n.Reason)
	}
	return nil
}

// pickSynapse loads the named synapse, or the only one that contains the project.
func pickSynapse(project, id string) (*synapse.Synapse, error) {
	st, err := synapse.DefaultStore()
	if err != nil {
		return nil, err
	}
	if id != "" {
		return st.Load(id)
	}
	pid, err := projectid.Read(project)
	if err != nil {
		return nil, cli.UsageErrorf("%s has no project id, so its synapse is unknown: pass --synapse <id> (see `dendrite synapse list`)", project)
	}
	syns, err := st.ReferencingProject(pid)
	if err != nil {
		return nil, err
	}
	switch len(syns) {
	case 0:
		return nil, cli.UsageErrorf("this project is in no synapse: pass --synapse <id> (see `dendrite synapse list`)")
	case 1:
		return syns[0], nil
	}
	ids := make([]string, 0, len(syns))
	for _, s := range syns {
		ids = append(ids, s.ID)
	}
	return nil, cli.UsageErrorf("this project is in several synapses (%s): pass --synapse <id>", strings.Join(ids, ", "))
}
