package hook

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/pkg/coreclient/coretest"
	"Dendrite/pkg/personalcontext/canvas"
	"Dendrite/pkg/rag/ragtest"
	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/rpc"
)

const designID = "f7dcf6aa-eeea-81a8-8009-25de2af582d2"

// mergeRig is a repository on main with one Svelte component, linked to a design that has it too.
type mergeRig struct {
	t         *testing.T
	repo      string
	state     string
	component map[string]any
	updates   int
}

func newMergeRig(t *testing.T) *mergeRig {
	r := &mergeRig{t: t, repo: t.TempDir(), state: t.TempDir(), component: map[string]any{"id": "c1", "name": "Card", "path": ""}}
	coretest.UseStandin(t)
	ragtest.UseStandin(t, "1.17.0")
	srv := httptest.NewServer(http.HandlerFunc(r.penpot))
	t.Cleanup(srv.Close)
	for name, value := range map[string]string{rpc.BaseURLEnv: srv.URL, rpc.TokenEnv: "secret-token", "DENDRITE_STATE_DIR": r.state} {
		t.Setenv(name, value)
	}
	testkit.GitInit(t, r.repo, "main")
	r.commit("Card.svelte", "prop:title")
	t.Chdir(r.repo)
	return r
}

func (r *mergeRig) penpot(w http.ResponseWriter, req *http.Request) {
	if strings.HasSuffix(req.URL.Path, "/update-file") {
		var in rpc.UpdateFileParams
		testkit.Check(r.t, json.NewDecoder(req.Body).Decode(&in))
		r.component, r.updates = in.Changes[0], r.updates+1
		delete(r.component, "type")
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"id": designID, "name": "Library", "data": map[string]any{"components": map[string]any{"c1": r.component}}})
}

func (r *mergeRig) commit(name, content string) {
	testkit.WriteFile(r.t, filepath.Join(r.repo, name), content, 0o644)
	testkit.Git(r.t, r.repo, "add", "-A")
	testkit.Git(r.t, r.repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "work")
}

func (r *mergeRig) link() {
	testkit.WriteFile(r.t, filepath.Join(r.state, "canvas_relations.json"), `{"DEN-1":{"frame_links":[{"file_id":"`+designID+`"}]}}`, 0o644)
}

// merge runs the hook, which must never fail.
func (r *mergeRig) merge(args ...string) string {
	r.t.Helper()
	var out bytes.Buffer
	if err := runCmd(context.Background(), &out, append([]string{"hook", "post-merge"}, args...)...); err != nil {
		r.t.Errorf("post-merge failed: %v", err)
	}
	return out.String()
}

func TestPostMergeShowsFirstAndWritesOnlyWhenTheProjectSaysSo(t *testing.T) {
	r := newMergeRig(t)
	testkit.Equal(t, "without a linked design", r.merge(), "")
	r.link()
	testkit.Contains(t, r.merge(), "Penpot would show in Library, Card: Implemented: Card.svelte Props: title", "Dry run")

	r.commit(".github/dendrite/directives.toml", "schema = 1\n[penpot]\nsync = true\n")
	testkit.Contains(t, r.merge("--dry-run"), "Dry run")
	testkit.Equal(t, "updates before the first real run", r.updates, 0)

	testkit.Contains(t, r.merge(), "Penpot shows in Library, Card")
	testkit.Equal(t, "annotation", r.component["annotation"], any("[dendrite]\nImplemented: Card.svelte\nProps: title\n[/dendrite]"))
	testkit.Equal(t, "nothing changed since", r.merge(), "")
	testkit.Equal(t, "updates", r.updates, 1)

	cli.Globals.JSON = true
	t.Cleanup(func() { cli.Globals.JSON = false })
	var out bytes.Buffer
	testkit.Check(t, runPostMerge(context.Background(), &out, r.repo, false))
	testkit.Contains(t, out.String(), `"written": true`)
}

func TestPostMergeLeavesOtherBranchesAloneAndReportsProblems(t *testing.T) {
	r := newMergeRig(t)
	r.link()
	testkit.Git(t, r.repo, "checkout", "-q", "-b", "feature")
	testkit.Equal(t, "on a feature branch", r.merge(), "")
	testkit.Git(t, r.repo, "checkout", "-q", "main")

	t.Setenv(rpc.TokenEnv, "")
	testkit.Contains(t, r.merge(), "[!] Penpot: design "+designID, rpc.TokenEnv, "next run")

	testkit.WriteFile(t, filepath.Join(r.repo, ".github/dendrite/directives.toml"), "nonsense", 0o644)
	testkit.Contains(t, r.merge(), "[!] Penpot back-sync:", "directives")
	testkit.WriteFile(t, filepath.Join(r.state, "canvas_relations.json"), "{", 0o644)
	testkit.Contains(t, r.merge(), "read the design links")
	t.Chdir(t.TempDir())
	testkit.Contains(t, r.merge(), "[!] Penpot back-sync:")
}

// The file a project is connected to belongs to no ticket, so the back-sync never writes to it.
func TestPostMergeLeavesTheConnectedFileOfTheProjectAlone(t *testing.T) {
	r := newMergeRig(t)
	link := testkit.Build(t, func() (design.Link, error) {
		return design.ParseURL("http://localhost:9000/#/workspace?file-id=" + designID)
	})
	testkit.Check(t, canvas.ConnectProject(link))
	r.commit(".github/dendrite/directives.toml", "schema = 1\n[penpot]\nsync = true\n")
	testkit.Equal(t, "with only the connected file", r.merge(), "")
	testkit.Equal(t, "updates", r.updates, 0)

	testkit.Check(t, canvas.NewPenpotUIBridge(nil, "").LinkFrame("DEN-1", link))
	testkit.Contains(t, r.merge(), "Penpot shows in Library, Card")
	testkit.Equal(t, "updates once a ticket links it", r.updates, 1)
}
