package chronos

import (
	"Dendrite/cmd/dendrite/internal/clitest"
	"Dendrite/pkg/planesvc"
	"Dendrite/pkg/synapse"
	"Dendrite/pkg/tracker/plane"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// requestAPI is a workspace with three projects (DOC = this repository, IMG = a peer, BIL = a
// stranger). Issues created in a project are kept and listed back, like Plane does.
type requestAPI struct {
	mu     sync.Mutex
	issues map[string][]map[string]any // project id -> issues
}

func (f *requestAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	p := r.URL.Path
	switch {
	case p == "/api/v1/workspaces/ws/projects/":
		writeJSON(w, map[string]any{"results": []map[string]string{
			{"id": "p-doc", "name": "app", "identifier": "DOC"},
			{"id": "p-img", "name": "imagelib", "identifier": "IMG"},
			{"id": "p-bil", "name": "billing", "identifier": "BIL"}}})
	case strings.HasSuffix(p, "/states/"):
		writeJSON(w, map[string]any{"results": []map[string]any{{"id": "s-todo", "name": "Todo", "group": "unstarted"}}})
	case strings.HasSuffix(p, "/issues/") && r.Method == http.MethodGet:
		f.listIssues(w, projectOf(p))
	case strings.HasSuffix(p, "/issues/") && r.Method == http.MethodPost:
		f.createIssue(w, r, projectOf(p))
	default: // issue relations and anything else answer an empty object
		writeJSON(w, map[string]any{})
	}
}

func writeJSON(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }

func (f *requestAPI) listIssues(w http.ResponseWriter, proj string) {
	list := f.issues[proj]
	if list == nil {
		list = []map[string]any{} // Plane lists an empty project as [], never null
	}
	writeJSON(w, map[string]any{"results": list, "next_page_results": false})
}

func (f *requestAPI) createIssue(w http.ResponseWriter, r *http.Request, proj string) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	n := len(f.issues[proj]) + 1
	for k, v := range body { // Plane never answers null: drop what the request left empty
		if v == nil {
			delete(body, k)
		}
	}
	body["id"] = fmt.Sprintf("%s-uuid-%d", proj, n)
	body["sequence_id"] = n
	body["labels"] = []string{}
	f.issues[proj] = append(f.issues[proj], body)
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, body)
}

func projectOf(path string) string {
	parts := strings.Split(path, "/")
	for i, s := range parts {
		if s == "projects" && i+1 < len(parts) {
			return parts[i+1]
		}
	}
	return ""
}

func (f *requestAPI) created(project string) []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.issues[project]...)
}

type requestFixture struct {
	client *plane.Client
	api    *requestAPI
	self   string // this repository (DOC)
	peer   string // its peer (IMG)
}

// newRequestFixture creates two repositories in one synapse "mesh" (self "doc", peer "imagelib"),
// with this one linked to Plane project DOC.
func newRequestFixture(t *testing.T) requestFixture {
	t.Helper()
	clitest.PlainOutput(t)
	t.Setenv("DENDRITE_HOME", t.TempDir())
	api := &requestAPI{issues: map[string][]map[string]any{}}
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)
	t.Setenv("PLANE_BASE_URL", server.URL)
	client, err := plane.NewClient(plane.Config{BaseURL: server.URL, WorkspaceSlug: "ws", ProjectID: "p-doc", DirectToken: "k"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	self, peer := filepath.Join(t.TempDir(), "app"), filepath.Join(t.TempDir(), "imagelib")
	for _, d := range []string{self, peer} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		clitest.MigrateGit(t, d, "init", "-q")
	}
	if err := plane.WriteLink(self, plane.ProjectLink{Identifier: "DOC", ProjectID: "p-doc", Name: "app", Workspace: "ws"}); err != nil {
		t.Fatal(err)
	}
	clitest.SaveRequestSynapse(t, "mesh", []clitest.ReqMember{{Alias: "doc", Dir: self, Plane: "DOC"}, {Alias: "imagelib", Dir: peer, Plane: "IMG"}})
	return requestFixture{client: client, api: api, self: self, peer: peer}
}

// assertContains requires every want in s.
func assertContains(t *testing.T, what, s string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(s, w) {
			t.Errorf("%s lacks %q: %s", what, w, s)
		}
	}
}

func TestPlaneRequest_CreatesTheTicketInThePeersProject(t *testing.T) {
	fx := newRequestFixture(t)
	var out bytes.Buffer
	o := planeRequestOptions{Target: "imagelib", Name: "Expose a batch resize API", Desc: "app needs it\nfor thumbnails"}
	if err := planeRequest(context.Background(), fx.client, planesvc.Default(), fx.self, o, &out); err != nil {
		t.Fatalf("request: %v\n%s", err, out.String())
	}
	got := fx.api.created("p-img")
	if len(got) != 1 || got[0]["name"] != "Expose a batch resize API" || got[0]["external_source"] != "dendrite-synapse:mesh" {
		t.Fatalf("expected one request issue in the peer's project, got %v (%s)", got, out.String())
	}
	desc, _ := got[0]["description_html"].(string)
	assertContains(t, "description", desc, "Requested by <b>DOC</b>", "synapse <code>mesh</code>", "thumbnails")
	assertContains(t, "output", out.String(), "IMG-1")
	if len(fx.api.created("p-doc")) != 0 {
		t.Error("nothing may be created in this repository's own project")
	}
}

func TestPlaneRequest_IsIdempotent(t *testing.T) {
	fx := newRequestFixture(t)
	o := planeRequestOptions{Target: "imagelib", Name: "Expose a batch resize API", Desc: "app needs it"}
	var out bytes.Buffer
	for i := 0; i < 2; i++ {
		out.Reset()
		if err := planeRequest(context.Background(), fx.client, planesvc.Default(), fx.self, o, &out); err != nil {
			t.Fatal(err)
		}
	}
	if len(fx.api.created("p-img")) != 1 {
		t.Errorf("asking twice must not duplicate the ticket (issues %d)", len(fx.api.created("p-img")))
	}
	assertContains(t, "output", out.String(), "already has this request")
}

func TestPlaneRequest_RefusesAProjectThatIsNotAPeer(t *testing.T) {
	fx := newRequestFixture(t)
	for _, target := range []string{"BIL", "billing-service", "doc"} { // a stranger, a stranger by alias, and itself
		err := planeRequest(context.Background(), fx.client, planesvc.Default(), fx.self, planeRequestOptions{Target: target, Name: "n", Desc: "d"}, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "not a peer") {
			t.Errorf("target %q: %v", target, err)
		}
	}
	if len(fx.api.created("p-bil")) != 0 {
		t.Error("nothing may be created for a non-peer")
	}
}

// twoSynapses puts the peer in a second synapse "other" as well.
func twoSynapses(t *testing.T) requestFixture {
	t.Helper()
	fx := newRequestFixture(t)
	clitest.SaveRequestSynapse(t, "other", []clitest.ReqMember{{Alias: "doc", Dir: fx.self, Plane: "DOC"}, {Alias: "img", Dir: fx.peer, Plane: "IMG"}})
	return fx
}

func TestPlaneRequest_APeerInSeveralSynapsesNeedsTheSynapseFlag(t *testing.T) {
	fx := twoSynapses(t)
	err := planeRequest(context.Background(), fx.client, planesvc.Default(), fx.self, planeRequestOptions{Target: "IMG", Name: "n", Desc: "d"}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("an ambiguous peer must be refused")
	}
	assertContains(t, "error", err.Error(), "--synapse", "mesh", "other")
	if len(fx.api.created("p-img")) != 0 {
		t.Fatal("nothing may be created before the synapse is chosen")
	}
}

func TestPlaneRequest_TheChosenSynapseIsRecorded(t *testing.T) {
	fx := twoSynapses(t)
	o := planeRequestOptions{Target: "IMG", Name: "n", Desc: "d", Synapse: "other"}
	if err := planeRequest(context.Background(), fx.client, planesvc.Default(), fx.self, o, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := fx.api.created("p-img"); len(got) != 1 || got[0]["external_source"] != "dendrite-synapse:other" {
		t.Fatalf("the request must carry the chosen synapse: %v", got)
	}
	o.Synapse = "nope"
	if err := planeRequest(context.Background(), fx.client, planesvc.Default(), fx.self, o, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "not in synapse") {
		t.Fatalf("an unknown synapse must be rejected, got %v", err)
	}
}

func TestPlaneRequest_PeerWithoutAPlaneProjectGetsAHint(t *testing.T) {
	fx := newRequestFixture(t)
	clitest.SaveRequestSynapse(t, "mesh", []clitest.ReqMember{{Alias: "doc", Dir: fx.self, Plane: "DOC"}, {Alias: "imagelib", Dir: fx.peer, Plane: ""}})
	err := planeRequest(context.Background(), fx.client, planesvc.Default(), fx.self, planeRequestOptions{Target: "imagelib", Name: "n", Desc: "d"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "synapse set-plane mesh imagelib") {
		t.Fatalf("expected the set-plane hint, got %v", err)
	}
}

func TestPlaneRequest_NeedsNameAndDescription(t *testing.T) {
	fx := newRequestFixture(t)
	if err := planeRequest(context.Background(), fx.client, planesvc.Default(), fx.self, planeRequestOptions{Target: "imagelib", Name: "n"}, &bytes.Buffer{}); err == nil {
		t.Fatal("a request without a description must be rejected")
	}
}

func TestChronosNext_SynapseFilterKeepsOnlyRequestsFromThatSynapse(t *testing.T) {
	fx := newRequestFixture(t)
	fx.api.mu.Lock()
	fx.api.issues["p-doc"] = []map[string]any{
		{"id": "i-1", "name": "[DEN-1] ordinary urgent work", "sequence_id": 1, "state": "s-todo", "priority": "urgent"},
		{"id": "i-2", "name": "[DEN-2] asked by a peer", "sequence_id": 2, "state": "s-todo", "priority": "low", "external_source": "dendrite-synapse:mesh"},
		{"id": "i-3", "name": "[DEN-3] asked through another synapse", "sequence_id": 3, "state": "s-todo", "priority": "high", "external_source": "dendrite-synapse:other"},
	}
	fx.api.mu.Unlock()

	var out bytes.Buffer
	if err := runChronosNext(context.Background(), fx.client, "", "", "mesh", &out); err != nil {
		t.Fatalf("next --synapse: %v", err)
	}
	if !strings.Contains(out.String(), "DEN-2") || strings.Contains(out.String(), "DEN-1\n") || strings.Contains(out.String(), "DEN-3") {
		t.Errorf("only the mesh request may be considered:\n%s", out.String())
	}

	out.Reset()
	if err := runChronosNext(context.Background(), fx.client, "", "", "", &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "DEN-1") {
		t.Errorf("without the filter the urgent ticket wins:\n%s", out.String())
	}
}

func TestPlaneRequest_RelatesToDoesNotBlockTheSourceTicket(t *testing.T) {
	fx := newRequestFixture(t)
	fx.api.mu.Lock()
	fx.api.issues["p-doc"] = []map[string]any{{"id": "doc-1", "name": "[DEN-1] needs thumbnails", "sequence_id": 1, "state": "s-todo"}}
	fx.api.mu.Unlock()

	var out bytes.Buffer
	o := planeRequestOptions{Target: "imagelib", Name: "Batch resize", Desc: "nice to have for DEN-1", From: "DEN-1", RelatesTo: true}
	if err := planeRequest(context.Background(), fx.client, planesvc.Default(), fx.self, o, &out); err != nil {
		t.Fatalf("request: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "DEN-1 is now related to IMG-1") || strings.Contains(out.String(), "blocked") {
		t.Errorf("--relates-to must only relate the source ticket:\n%s", out.String())
	}
}

func TestPlaneRequest_FromLinksTheSourceTicketAndLinkResolvesPeerTickets(t *testing.T) {
	fx := newRequestFixture(t)
	fx.api.mu.Lock()
	fx.api.issues["p-doc"] = []map[string]any{{"id": "doc-1", "name": "[DEN-1] needs thumbnails", "sequence_id": 1, "state": "s-todo"}}
	fx.api.mu.Unlock()

	var out bytes.Buffer
	o := planeRequestOptions{Target: "imagelib", Name: "Batch resize", Desc: "for DEN-1", From: "DEN-1"}
	if err := planeRequest(context.Background(), fx.client, planesvc.Default(), fx.self, o, &out); err != nil {
		t.Fatalf("request: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "DEN-1 is now blocked by IMG-1") {
		t.Errorf("--from must link the source ticket:\n%s", out.String())
	}
	if desc, _ := fx.api.created("p-img")[0]["description_html"].(string); !strings.Contains(desc, "Needed by <b>DEN-1</b>") {
		t.Errorf("the request must name the ticket that needs it: %q", desc)
	}

	// `chronos link` can now name the peer's ticket from this project.
	uuid, err := resolvePlaneTicketUUID(context.Background(), fx.client, "IMG-1")
	if err != nil || uuid != "p-img-uuid-1" {
		t.Errorf("IMG-1 resolved to %q, %v", uuid, err)
	}
	if _, err := resolvePlaneTicketUUID(context.Background(), fx.client, "IMG-99"); err == nil {
		t.Error("an unknown peer ticket must not resolve")
	}
}

func TestRequestBodyNamesThePeersMergeTarget(t *testing.T) {
	g := synapse.PeerGroup{Synapse: "eco", Self: "control"}
	with := requestBody("DEN", g, synapse.Peer{Alias: "core", Branch: "release/2"}, planeRequestOptions{Desc: "do it"})
	if !strings.Contains(with, "Merge target: <code>release/2</code>") || !strings.Contains(with, "core declares in synapse <code>eco</code>") {
		t.Errorf("body = %s", with)
	}
	without := requestBody("DEN", g, synapse.Peer{Alias: "core"}, planeRequestOptions{Desc: "do it"})
	if strings.Contains(without, "Merge target") {
		t.Errorf("a peer with the default branch names none: %s", without)
	}
}
