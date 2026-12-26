package testintel

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/dotenv"
	"Dendrite/pkg/projectid"
	"Dendrite/pkg/sidecar"
	"Dendrite/pkg/synapse"
	"Dendrite/pkg/testintel/eval"
	"Dendrite/pkg/testintel/models"
	"Dendrite/pkg/tracker/plane"

	"github.com/spf13/cobra"
)

// evalFlags are the flags of `dendrite test eval`.
type evalFlags struct {
	goldset, pairs, out, state         string
	repos                              map[string]string
	rungs, extra                       []string
	sample, generateSample, paidSample int
	maxUSD                             float64
	timeout                            time.Duration
	models                             models.Options
}

// evalResult is what --json prints: the report, its targets and the files written.
type evalResult struct {
	*eval.Report
	Targets []eval.Target `json:"targets"`
	Files   []string      `json:"files"`
}

// NewEvalCmd builds `dendrite test eval`: Test Intelligence measured on the gold set, for every rung of the ladder.
func NewEvalCmd() *cobra.Command {
	var f evalFlags
	cmd := &cobra.Command{
		Use:   "eval",
		Short: "Measure Test Intelligence on the gold set and calibrate the REUSE threshold of every rung",
		Long: "Runs both stages over a labelled gold set on each rung (degraded, local, gateway) and writes\n" +
			"eval-report.md and thresholds.json beside the gold set. Every answer is kept in a journal, so a\n" +
			"stopped run resumes where it was. Local models run one at a time and are unloaded afterwards;\n" +
			"no model is downloaded. Paid models run only with both --paid-sample and --max-usd, and stop at that\n" +
			"limit, answers of earlier runs included.\n" +
			"The degraded rung is always reported, and a rung that cannot run is listed with the reason.",
		Example: "dendrite test eval --goldset docs/specs/test-intel/goldset.jsonl --json\n" +
			"dendrite test eval --sample 20 --generate-sample 5 --offline --out /tmp/eval\n" +
			"dendrite test eval --rung gateway --paid-sample 30 --max-usd 0.05 --out /tmp/eval\n" +
			"dendrite test eval --rung degraded --repo rag-rs=../dendrite-rag-rs",
		Args: cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runEval(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), f)
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&f.goldset, "goldset", "docs/specs/test-intel/goldset.jsonl", "Labelled steps, one JSON object per line")
	fl.StringVar(&f.pairs, "pairs", "", "Labelled step pairs that check the thresholds (default: cukereuse-pairs.jsonl beside the gold set)")
	fl.StringVar(&f.out, "out", "", "Directory of the report and the thresholds (default: the gold set's)")
	fl.StringVar(&f.state, "state", "", "Directory of the journal (default: cache/testintel-eval in the Dendrite home)")
	fl.StringToStringVar(&f.repos, "repo", nil, "Checkout of a gold set repository, name=path (default: this project and its synapse peers)")
	fl.StringSliceVar(&f.rungs, "rung", []string{"local", "gateway", "degraded"}, "Rungs to measure")
	fl.StringSliceVar(&f.extra, "model", nil, "More free local gateway models to measure in Stage 1")
	fl.IntVar(&f.sample, "sample", 0, "Gold rows to bind on the free rungs (0: all)")
	fl.IntVar(&f.generateSample, "generate-sample", 0, "Gold rows each local chat model decomposes (0: all)")
	fl.IntVar(&f.paidSample, "paid-sample", 0, "Gold rows and pairs each paid stage measures; paid models run only with this and --max-usd")
	fl.Float64Var(&f.maxUSD, "max-usd", 0, "Most to spend on paid models, in US dollars; paid models run only with this and --paid-sample")
	fl.DurationVar(&f.timeout, "timeout", 2*time.Minute, "Longest wait for one model answer")
	fl.BoolVar(&f.models.Offline, "offline", false, "Never use gateway models")
	return cmd
}

func runEval(ctx context.Context, out, progress io.Writer, f evalFlags) error {
	cfg, err := f.config(ctx, progress)
	if err != nil {
		return err
	}
	defer cfg.Core.Close()
	report, err := eval.Run(ctx, cfg)
	if err != nil {
		return err
	}
	if err := report.Write(f.out, evalHeader(f, cfg)); err != nil {
		return err
	}
	result := evalResult{Report: report, Targets: report.Targets(),
		Files: []string{filepath.Join(f.out, eval.ReportFile), filepath.Join(f.out, eval.ThresholdsFile)}}
	if cli.Globals.JSON {
		return cli.WriteJSON(out, result)
	}
	return printEval(out, result)
}

// config reads the labelled files and resolves the repositories and the models. It fills the defaults of f.
func (f *evalFlags) config(ctx context.Context, progress io.Writer) (eval.Config, error) {
	cfg := eval.Config{Sample: f.sample, GenerateSample: f.generateSample, PaidSample: f.paidSample, Progress: progress}
	dir := filepath.Dir(f.goldset)
	home, err := projectid.HomeDir()
	if err != nil {
		return cfg, err
	}
	f.out = orDefault(f.out, dir)
	f.pairs = orDefault(f.pairs, filepath.Join(dir, "cukereuse-pairs.jsonl"))
	cfg.State = orDefault(f.state, filepath.Join(home, "cache", "testintel-eval"))
	if cfg.Rungs, err = parseRungs(f.rungs); err != nil {
		return cfg, err
	}
	if cfg.Rows, err = readFile(f.goldset, eval.ReadGoldset); err != nil {
		return cfg, err
	}
	if cfg.Pairs, err = readFile(f.pairs, eval.ReadPairs); err != nil {
		return cfg, err
	}
	cfg.Repos = knownRepos(".")
	for name, path := range f.repos {
		cfg.Repos[name] = path
	}
	f.models.Key = dotenv.Lookup(home, "LITELLM_MASTER_KEY")
	matrix, err := eval.ResolveMatrix(ctx, f.models, f.extra, &eval.Meter{Limit: f.maxUSD}, f.timeout)
	if err != nil {
		fmt.Fprintf(progress, "no chat models: %v\n", err)
	}
	cfg.Local, cfg.Paid = matrix.Local, matrix.Paid
	cfg.Core = coreclient.New(sidecar.DefaultLocator())
	return cfg, nil
}

func orDefault(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func readFile[T any](path string, read func(io.Reader) ([]T, error)) ([]T, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return read(file)
}

func parseRungs(names []string) ([]models.Rung, error) {
	var rungs []models.Rung
	for _, n := range names {
		switch r := models.Rung(n); r {
		case models.RungLocal, models.RungGateway, models.RungDegraded:
			rungs = append(rungs, r)
		default:
			return nil, cli.UsageErrorf("unknown rung %q: use local, gateway or degraded", n)
		}
	}
	return rungs, nil
}

// selfRepo is the gold set's name for this repository; its peers go by their synapse alias.
const selfRepo = "dendrite"

// knownRepos maps this project and its synapse peers to their checkouts.
func knownRepos(dir string) map[string]string {
	repos := map[string]string{}
	root, err := plane.FindRepoRoot(dir)
	if err != nil {
		return repos
	}
	repos[selfRepo] = root
	id, err := projectid.Read(root)
	if err != nil {
		return repos
	}
	st, err := synapse.DefaultStore()
	if err != nil {
		return repos
	}
	groups, _ := synapse.PeersOf(st, nil, id)
	for _, g := range groups {
		for _, p := range g.Peers {
			if p.Path != "" {
				repos[p.Alias] = p.Path
			}
		}
	}
	return repos
}

// evalHeader says what the report was measured with, so a later run can be compared.
func evalHeader(f evalFlags, cfg eval.Config) []string {
	lines := []string{"Date: " + time.Now().UTC().Format("2006-01-02"), "Gold set: `" + filepath.Base(f.goldset) + "`"}
	seen := map[string]bool{}
	for _, row := range cfg.Rows {
		if !seen[row.Repo] {
			seen[row.Repo] = true
			lines = append(lines, fmt.Sprintf("Repository %s at commit %s", row.Repo, commitOf(cfg.Repos[row.Repo])))
		}
	}
	return lines
}

func commitOf(dir string) string {
	sha, err := exec.Command("git", "-C", dir, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(sha))
}

func printEval(out io.Writer, r evalResult) error {
	for _, rr := range r.Rungs {
		fmt.Fprintf(out, "%-9s %s; REUSE at or above %.2f\n", rr.Rung, rr.Status, rr.Threshold.Reuse)
	}
	for _, t := range r.Targets {
		state := "not measured"
		if t.Measured {
			state = fmt.Sprintf("%.3f, met: %t", t.Got, t.Met())
		}
		fmt.Fprintf(out, "%s (at least %.2f): %s\n", t.Name, t.Want, state)
	}
	_, err := fmt.Fprintln(out, "wrote "+strings.Join(r.Files, " and "))
	return err
}
