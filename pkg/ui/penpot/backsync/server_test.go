package backsync

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/rpc"
)

const (
	linked   = "f7dcf6aa-eeea-81a8-8009-25de2af582d2"
	unlinked = "f7dcf6aa-eeea-81a8-8009-000000000000"
	primary  = "74586453-2757-49ab-9dc8-d5349f4a1d30"
	ghost    = "103d2a3e-6dca-46a6-a52a-cd6210455615"
	card     = "3f0a4c1e-0000-4000-8000-000000000001"
)

// penpotServer keeps one design file and changes it as Penpot 2.18 was seen to: mod-component replaces the
// component, so what a change leaves out is gone; a stale revn is accepted and answered with the changes since.
type penpotServer struct {
	t          *testing.T
	revn       int
	components map[string]map[string]any
	calls      []string
	// status, when set, is the answer to the commands in it.
	status map[string]int
	// meanwhile runs before an update is applied, body can replace the answer to the nth get-file (from 1).
	meanwhile func(p *penpotServer) []rpc.Lagged
	body      map[int]string
}

func variantOf(id, value string) map[string]any {
	return map[string]any{"id": id, "name": "Button", "path": "Forms", "mainInstanceId": "main-" + value, "mainInstancePage": "page",
		"modifiedAt": "2026-12-24T17:12:03.391Z", "variantId": "group", "variantProperties": []any{map[string]any{"name": "variant", "value": value}}}
}

func newPenpot(t *testing.T) *penpotServer {
	return &penpotServer{t: t, revn: 16, status: map[string]int{}, body: map[int]string{}, components: map[string]map[string]any{
		primary: variantOf(primary, "primary"),
		ghost:   variantOf(ghost, "ghost"),
		card:    {"id": card, "name": "Card", "path": "", "mainInstanceId": "m", "mainInstancePage": "page", "annotation": "Use it once per page."},
	}}
}

func (p *penpotServer) open() (*rpc.Client, error) {
	srv := httptest.NewServer(p)
	p.t.Cleanup(srv.Close)
	return rpc.New(srv.URL, "secret-token", srv.Client())
}

func (p *penpotServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	command := strings.TrimPrefix(r.URL.Path, "/api/rpc/command/")
	p.calls = append(p.calls, command)
	if s := p.status[command]; s != 0 {
		w.WriteHeader(s)
		_, _ = w.Write([]byte(`{"type":"internal","hint":"it is\nbroken"}`))
		return
	}
	switch command {
	case "get-profile":
		_, _ = w.Write([]byte(`{"id":"u1"}`))
	case "get-file":
		p.serveFile(w)
	case "update-file":
		p.update(w, r)
	default:
		p.t.Errorf("unexpected command %s", command)
	}
}

func (p *penpotServer) count(command string) (n int) {
	for _, c := range p.calls {
		if c == command {
			n++
		}
	}
	return n
}

func (p *penpotServer) serveFile(w http.ResponseWriter) {
	if body := p.body[p.count("get-file")]; body != "" {
		_, _ = w.Write([]byte(body))
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"id": linked, "name": "UI library", "revn": p.revn, "vern": 3,
		"data": map[string]any{"pages": []string{}, "components": p.components}})
}

func (p *penpotServer) update(w http.ResponseWriter, r *http.Request) {
	var in rpc.UpdateFileParams
	testkit.Check(p.t, json.NewDecoder(r.Body).Decode(&in))
	if in.ID != linked || in.Vern != 3 || in.SessionID == "" {
		p.t.Errorf("update of %q with vern %d in session %q", in.ID, in.Vern, in.SessionID)
	}
	var lagged []rpc.Lagged
	if p.meanwhile != nil {
		lagged = p.meanwhile(p)
	}
	for _, change := range in.Changes {
		if change["type"] != "mod-component" {
			p.t.Errorf("change %v", change)
		}
		next := maps.Clone(change)
		delete(next, "type")
		p.components[change["id"].(string)] = next
	}
	p.revn++
	lagged = append(lagged, rpc.Lagged{Revn: p.revn, SessionID: in.SessionID, Changes: in.Changes})
	_ = json.NewEncoder(w).Encode(map[string]any{"revn": in.Revn, "lagged": lagged})
}

func (p *penpotServer) annotation(id string) string {
	text, _ := p.components[id]["annotation"].(string)
	return text
}

const buttonSource = `interface ButtonProps { variant?: "primary" | "ghost"; label: string }
export function Button({ variant = "primary", label }: ButtonProps) {
  return <button className={variant}>{label}</button>;
}
`

// The same component as a formatter with other settings would write it, with a comment added.
const buttonReformatted = `// The main action.
interface ButtonProps {
  variant?:
    | 'primary'
    | 'ghost';
  label: string;
}

export function Button({
  variant = 'primary',
  label
}: ButtonProps) {
  return (
    <button className={variant}>{label}</button>
  );
}
`

const cardSource = `<script lang="ts">
  let { title, tone = "info" }: { title: string; tone?: string } = $props();
</script>
<div>{title}</div>
`

// project is a repository with a UI library in ui/.
type project struct {
	t    *testing.T
	root string
}

func newProject(t *testing.T) project {
	p := project{t, t.TempDir()}
	testkit.GitInit(t, p.root, "main")
	testkit.Git(t, p.root, "config", "user.name", "t")
	testkit.Git(t, p.root, "config", "user.email", "t@example.com")
	testkit.WriteFile(t, filepath.Join(p.root, ".gitignore"), ".dendrite/\n", 0o644)
	p.commit(map[string]string{"ui/Button.tsx": buttonSource, "ui/Card.svelte": cardSource})
	return p
}

// commit writes the files (an empty one is removed) and commits them.
func (p project) commit(files map[string]string) {
	p.t.Helper()
	for name, content := range files {
		if content == "" {
			testkit.Git(p.t, p.root, "rm", "-q", name)
			continue
		}
		testkit.WriteFile(p.t, filepath.Join(p.root, name), content, 0o644)
	}
	testkit.Git(p.t, p.root, "add", "-A")
	testkit.Git(p.t, p.root, "commit", "-q", "-m", "work")
}

func (p project) statePath() string { return filepath.Join(p.root, ".dendrite", "penpot_sync.json") }

func (p project) options(server *penpotServer) Options {
	return Options{Root: p.root, Library: "ui", Links: []design.Link{{FileID: linked}, {FileID: linked, FrameID: "b"}},
		Write: true, StatePath: p.statePath(), Open: server.open}
}
