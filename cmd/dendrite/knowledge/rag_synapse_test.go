package knowledge

import (
	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/cmd/dendrite/internal/clitest"
	"Dendrite/pkg/projectid"
	"Dendrite/pkg/rag/ragtest"
	"Dendrite/pkg/synapse"
	"Dendrite/pkg/testkit"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func projectWithID(t *testing.T, name string) (dir, id string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	id, err := projectid.Ensure(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, id
}

func saveSynapse(t *testing.T, st *synapse.Store, id string, members ...synapse.Member) {
	t.Helper()
	if err := st.Save(&synapse.Synapse{ID: id, Name: id, State: synapse.StateActive, Members: members}); err != nil {
		t.Fatal(err)
	}
}

func TestPickSynapseNamesTheRightOneOrExplainsWhyNot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DENDRITE_HOME", home)
	st := synapse.NewStore(filepath.Join(home, "synapses"))
	a, aid := projectWithID(t, "a")
	b, bid := projectWithID(t, "b")
	c, cid := projectWithID(t, "c")
	lone, _ := projectWithID(t, "lone")
	m := func(dir, id, alias string) synapse.Member {
		return synapse.Member{ProjectID: id, Alias: alias, Role: synapse.RolePeer, PathHint: dir}
	}
	saveSynapse(t, st, "ab", m(a, aid, "a"), m(b, bid, "b"))
	saveSynapse(t, st, "bc", m(b, bid, "b"), m(c, cid, "c"))

	if s, err := pickSynapse(a, ""); err != nil || s.ID != "ab" {
		t.Errorf("a is only in ab: %v, %v", s, err)
	}
	if s, err := pickSynapse(b, "bc"); err != nil || s.ID != "bc" {
		t.Errorf("an explicit --synapse wins: %v, %v", s, err)
	}
	if _, err := pickSynapse(b, ""); err == nil || !strings.Contains(err.Error(), "several synapses (ab, bc)") {
		t.Errorf("b is in two synapses: %v", err)
	}
	if _, err := pickSynapse(lone, ""); err == nil || !strings.Contains(err.Error(), "in no synapse") {
		t.Errorf("lone: %v", err)
	}
	if _, err := pickSynapse(t.TempDir(), ""); err == nil || !strings.Contains(err.Error(), "no project id") {
		t.Errorf("a directory without a project id: %v", err)
	}
}

// TestRagSearchInTheTestNamespaces searches the whole synapse by default and one project when told to, or when
// the project has no synapse.
func TestRagSearchInTheTestNamespaces(t *testing.T) {
	ragtest.UseStandin(t, "1.17.0")
	t.Setenv("DENDRITE_HOME", t.TempDir())
	search := clitest.Output(func() *cobra.Command { return NewRagCmd() })
	api, web, lone := t.TempDir(), t.TempDir(), t.TempDir()
	clitest.SaveRequestSynapse(t, "eco", []clitest.ReqMember{{Alias: "api", Dir: api}, {Alias: "web", Dir: web}})
	args := func(project string, more ...string) []string {
		return append([]string{"rag", "search", "--corpus", "test_helpers", "--project", project}, more...)
	}
	for name, tc := range map[string]struct {
		args []string
		code int
		want []string
	}{
		"synapse":         {args(api, "login"), 0, []string{"across synapse eco (2 members, 2 hits)", "api", "web", "e2e/helpers/auth.ts:4-4", "loginAs"}},
		"project":         {args(api, "login", "--scope", "project"), 0, []string{"1 chunks, test_helpers", "loginAs"}},
		"no synapse":      {args(lone, "login"), 0, []string{"Searching this project only", "1 chunks"}},
		"nothing":         {args(api, "open"), 0, []string{"web skipped: nothing found in test_helpers (fill it with `dendrite test index`)"}},
		"nothing in one":  {args(lone, "open"), 1, []string{"nothing found in test_helpers"}},
		"unknown synapse": {args(api, "login", "--synapse", "nope"), 1, []string{"synapse: not found"}},
	} {
		t.Run(name, func(t *testing.T) {
			out, code := search(t, tc.args...)
			testkit.Equal(t, "failed", code != 0, tc.code != 0)
			testkit.Contains(t, out, tc.want...)
		})
	}
	t.Cleanup(func() { cli.Globals.JSON = false })
	out, _ := search(t, args(lone, "login", "--json")...)
	testkit.NotContains(t, out, "Searching this project only")
}
