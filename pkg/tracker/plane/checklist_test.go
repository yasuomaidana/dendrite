package plane

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"Dendrite/pkg/tracker"
)

const checklistSample = `# Status

## Milestone Progress Summary
| a | b |

### Milestone 1: Core
- [x] **PROJ-101**: Aligned Storage
- [ ] Ticket 9.2.1: DAG solver for pool (` + "`embedag-core`" + `)
  - [ ] nested acceptance criterion is ignored
- [~] APP-102 Layered Loader — fluent builder and overrides
### Milestone 2: Extras
- [ ] Untitled idea without an ID
- [x]
`

func TestParseChecklist_FormatsAndMilestones(t *testing.T) {
	items := ParseChecklist(checklistSample)
	if len(items) != 4 {
		t.Fatalf("got %d items; want 4: %+v", len(items), items)
	}
	want := []ChecklistItem{
		{Key: "PROJ-101", Title: "Aligned Storage", Milestone: "Milestone 1: Core", Status: tracker.StatusDone},
		{Key: "9.2.1", Title: "DAG solver for pool (`embedag-core`)", Milestone: "Milestone 1: Core", Status: tracker.StatusTodo},
		{Key: "APP-102", Title: "Layered Loader", Detail: "fluent builder and overrides", Milestone: "Milestone 1: Core", Status: tracker.StatusInProgress},
	}
	for i, w := range want {
		if items[i] != w {
			t.Errorf("item %d = %+v; want %+v", i, items[i], w)
		}
	}
	last := items[3]
	if !strings.HasPrefix(last.Key, "item-") || last.Milestone != "Milestone 2: Extras" {
		t.Errorf("unkeyed item = %+v; want hashed key under Milestone 2", last)
	}
	if again := ParseChecklist(checklistSample); again[3].Key != last.Key {
		t.Errorf("hashed keys must be stable")
	}
}

// checklistBoard is a Plane project that already holds PROJ-101 and Milestone 1. It records what an import sends.
type checklistBoard struct {
	*httptest.Server
	mu          sync.Mutex
	bodies      []map[string]interface{}
	moduleLinks int
}

func newChecklistBoard(t *testing.T) *checklistBoard {
	t.Helper()
	b := &checklistBoard{}
	const project = "/api/v1/workspaces/ws/projects/p"
	reply := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+project+"/states/{$}", reply(`{"results": [
		{"id": "st-todo", "name": "Todo", "group": "unstarted"},
		{"id": "st-prog", "name": "In Progress", "group": "started"},
		{"id": "st-verify", "name": "To Verify", "group": "started"},
		{"id": "st-done", "name": "Done", "group": "completed"}]}`))
	mux.HandleFunc("GET "+project+"/issues/{$}", reply(`{"results": [{"id": "old", "name": "[PROJ-101] Aligned Storage", "external_id": "PROJ-101", "external_source": "dendrite-checklist"}]}`))
	mux.HandleFunc("POST "+project+"/issues/{$}", b.createIssue)
	mux.HandleFunc("GET "+project+"/modules/{$}", reply(`{"results": [{"id": "m1", "name": "Milestone 1: Core"}]}`))
	mux.HandleFunc("POST "+project+"/modules/{$}", reply(`{"id": "m2", "name": "Milestone 2: Extras"}`))
	mux.HandleFunc("POST /api/workspaces/ws/projects/p/modules/{module}/issues/{$}", b.linkModule)
	b.Server = httptest.NewServer(mux)
	t.Cleanup(b.Close)
	return b
}

func (b *checklistBoard) createIssue(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var body map[string]interface{}
	raw, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(raw, &body)
	b.bodies = append(b.bodies, body)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"id": "new"}`))
}

func (b *checklistBoard) linkModule(w http.ResponseWriter, _ *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.moduleLinks++
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{}`))
}

func TestImportChecklist_CreatesOncePerKeyWithStatesAndModules(t *testing.T) {
	board := newChecklistBoard(t)
	c, err := NewClient(Config{BaseURL: board.URL, WorkspaceSlug: "ws", ProjectID: "p", DirectToken: "k"}, board.Client())
	if err != nil {
		t.Fatal(err)
	}

	rep, err := ImportChecklist(context.Background(), c, ParseChecklist(checklistSample), "DEV_STATUS.md")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Created != 3 || rep.Existing != 1 || rep.Modules != 1 || board.moduleLinks != 3 {
		t.Fatalf("report = %+v, module links %d; want 3 created, 1 existing, 1 new module, 3 links", rep, board.moduleLinks)
	}
	checkCreatedIssues(t, board.bodies)
}

func checkCreatedIssues(t *testing.T, bodies []map[string]interface{}) {
	t.Helper()
	if bodies[0]["name"] != "[9.2.1] DAG solver for pool (`embedag-core`)" || bodies[0]["state"] != "st-todo" {
		t.Errorf("first created issue = %v", bodies[0])
	}
	if bodies[1]["state"] != "st-prog" || !strings.Contains(bodies[1]["description_html"].(string), "fluent builder") {
		t.Errorf("in-progress item = %v", bodies[1])
	}
	for _, b := range bodies {
		if b["external_source"] != ChecklistSource || b["external_id"] == "" {
			t.Errorf("issue %v lacks its import marker", b["name"])
		}
	}
}
