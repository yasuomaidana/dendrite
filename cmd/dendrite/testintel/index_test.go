package testintel

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/cmd/dendrite/internal/clitest"
	"Dendrite/pkg/testintel/index"
	"Dendrite/pkg/testkit"

	"github.com/spf13/cobra"
)

var indexOutput = clitest.Output(func() *cobra.Command { return NewIndexCmd() })

// TestIndexCommand indexes the repository of evalEnv by path, as a table and as JSON.
func TestIndexCommand(t *testing.T) {
	_, dir := evalEnv(t)
	t.Chdir(t.TempDir()) // outside a repository
	app := filepath.Join(dir, "app")
	out, code := indexOutput(t, "index", "--repos", app)
	testkit.Equal(t, "exit", code, 0)
	testkit.Contains(t, squeeze(out), "PROJECT HELPERS SPECS FIXTURES FILES UNREADABLE EMBEDDER TIME app 1 0 0 1 0 none")

	t.Cleanup(func() { cli.Globals.JSON = false })
	out, code = indexOutput(t, "index", "--json", "--repos", app)
	testkit.Equal(t, "exit", code, 0)
	var got []index.Report
	testkit.Check(t, json.Unmarshal([]byte(out), &got))
	testkit.Equal(t, "root", got[0].Root, app)
	testkit.Equal(t, "helpers", got[0].Namespaces[index.Helpers], 1)
}

func TestIndexCommandErrors(t *testing.T) {
	_, dir := evalEnv(t)
	t.Chdir(t.TempDir())
	clitest.UsageErrors(indexOutput)(t, [][]string{{"index", "extra"}, {"index"}})
	out, code := indexOutput(t, "index", "--repos", filepath.Join(dir, "app")+","+filepath.Join(dir, "gone"))
	if code == 0 {
		t.Error("a project that was not indexed must fail the command")
	}
	testkit.Contains(t, squeeze(out), "app 1 0 0 1", "[-] gone:", "1 of 2 projects were not indexed")
	if runIndex(context.Background(), brokenWriter{}, index.Indexer{}, []index.Repo{{Root: filepath.Join(dir, "gone")}}) == nil {
		t.Error("a failed write must be reported")
	}
}

// TestReposToIndex lists this project first, under its own name, then its peers and the extra paths, each once.
func TestReposToIndex(t *testing.T) {
	t.Setenv("DENDRITE_HOME", t.TempDir())
	base := testkit.Build(t, func() (string, error) { return filepath.EvalSymlinks(t.TempDir()) })
	dir := func(name string) string {
		d := filepath.Join(base, name)
		testkit.WriteFile(t, filepath.Join(d, "README.md"), "", 0o644)
		testkit.GitInit(t, d, "main")
		return d
	}
	self, peer, extra := dir("service"), dir("lib"), dir("app")
	clitest.SaveRequestSynapse(t, "eco", []clitest.ReqMember{{Alias: "control", Dir: self}, {Alias: "a-peer", Dir: peer}, {Alias: "b-peer", Dir: dir("other")}})
	var names []string
	for _, r := range reposToIndex(self, []string{extra, peer}) {
		names = append(names, r.Name)
	}
	testkit.Equal(t, "names", len(names), 4)
	for i, want := range []string{"service", "a-peer", "app", "b-peer"} {
		testkit.Equal(t, "project", names[i], want)
	}
}
