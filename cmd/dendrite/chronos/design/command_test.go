package design

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Dendrite/cmd/dendrite/internal/clitest"
	"Dendrite/cmd/dendrite/internal/planecli"
	"Dendrite/pkg/personalcontext/canvas"
	"Dendrite/pkg/planesvc/planetest"
	"Dendrite/pkg/testkit"
	"Dendrite/pkg/tracker/plane"
	"Dendrite/pkg/ui/penpot/drift"
)

func TestMain(m *testing.M) { clitest.Main(m) }

const boardURL = "http://localhost:9000/#/workspace?file-id=f7dcf6aa-eeea-81a8-8009-25867ec1bf36&board-id=72969042-a33f-4fa6-8812-9d1168198c49"

// boardWithTicket points the commands at a Plane board holding DEN-377 and at an empty state directory.
func boardWithTicket(t *testing.T) *planetest.Board {
	t.Helper()
	clitest.JsonOutput(t, false)
	t.Setenv("DENDRITE_HOME", t.TempDir())
	t.Setenv("DENDRITE_STATE_DIR", t.TempDir())
	board := planetest.NewBoard(t, map[string]string{"DEN-377": "In Progress"})
	board.SetDescription("DEN-377", "<ul><li>[AC-1] a button</li></ul>")
	client, err := plane.NewClient(plane.Config{BaseURL: board.URL, WorkspaceSlug: planetest.BoardWorkspace, ProjectID: planetest.BoardProject, DirectToken: "k"}, board.Client())
	setClient(t, client, err)
	return board
}

func setClient(t *testing.T, client *plane.Client, err error) {
	prev := planecli.NewPlaneClient
	planecli.NewPlaneClient = func() (*plane.Client, error) { return client, err }
	t.Cleanup(func() { planecli.NewPlaneClient = prev })
}

func run(args ...string) (string, error) { return runDesign(append([]string{"link"}, args...)...) }

func runDesign(args ...string) (string, error) {
	var buf bytes.Buffer
	err := clitest.Runner(NewCmd)(context.Background(), &buf, append([]string{"design"}, args...)...)
	return buf.String(), err
}

func TestLinkStoresTheBoardAndTellsTheTicket(t *testing.T) {
	board := boardWithTicket(t)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"den-377", boardURL, "--ac", "1"}, "[✓] Linked the Penpot board to DEN-377 [AC-1]\n"},
		{[]string{"DEN-377", strings.Split(boardURL, "&")[0]}, "[✓] Linked the Penpot file to DEN-377\n"},
	} {
		if out, err := run(c.args...); err != nil || out != c.want {
			t.Fatalf("%v: err = %v\n%s", c.args, err, out)
		}
	}
	links, err := canvas.NewPenpotUIBridge(nil, "").FrameLinks("DEN-377")
	if err != nil || len(links) != 2 || links[0].AC != "AC-1" || links[0].URL != boardURL || links[1].AC != "" {
		t.Errorf("links = %+v, %v", links, err)
	}
	if texts := strings.Join(board.Texts("DEN-377"), "\n"); !strings.Contains(texts, "[dendrite:note] Penpot board linked to [AC-1]: http://localhost:9000/#/workspace?file-id=") {
		t.Errorf("comments = %s", texts)
	}
}

// refused runs the command and wants an error that says want.
func refused(t *testing.T, want string, args ...string) {
	t.Helper()
	if out, err := run(args...); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("%v: err = %v, want %q\n%s", args, err, want, out)
	}
}

func TestLinkRefusesWhatItCannotAttach(t *testing.T) {
	board := boardWithTicket(t)
	refused(t, "not a Penpot", "DEN-377", "http://localhost/x")
	refused(t, "has no [AC-2]", "DEN-377", boardURL, "--ac", "2")
	refused(t, "DEN-999", "DEN-999", boardURL)
	if len(board.Texts("DEN-377")) != 0 {
		t.Error("a refused link was announced")
	}
}

func TestLinkReportsWhatFails(t *testing.T) {
	board := boardWithTicket(t)
	board.Fail("comments/", 0)
	refused(t, "the link is stored, but", "DEN-377", boardURL)
	store := filepath.Join(os.Getenv("DENDRITE_STATE_DIR"), "canvas_relations.json")
	if err := os.WriteFile(store, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	refused(t, store, "DEN-377", boardURL)
	setClient(t, nil, errors.New("no key"))
	refused(t, "no key", "DEN-377", boardURL)
}

// checked runs the check on dir and wants an output that says want and the number of comments on the ticket.
func checked(t *testing.T, board *planetest.Board, dir, want string, comments int) {
	t.Helper()
	out, err := runDesign("check", "den-377", "--worktree", dir)
	if err != nil || !strings.Contains(out, want) || strings.Contains(out, "secret-token") {
		t.Errorf("err = %v, want %q:\n%s", err, want, out)
	}
	if got := board.Texts("DEN-377"); len(got) != comments {
		t.Errorf("%q: comments = %q, want %d", want, got, comments)
	}
}

func TestCheckReportsTheDriftOnTheTicketOnce(t *testing.T) {
	board := boardWithTicket(t)
	data, err := os.ReadFile("../../../../pkg/ui/penpot/design/testdata/live-scratch.json")
	testkit.Check(t, err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(data) }))
	defer srv.Close()
	t.Setenv("PENPOT_BACKEND_URL", srv.URL)
	t.Setenv("PENPOT_ACCESS_TOKEN", "secret-token")
	dir := t.TempDir()
	testkit.GitInit(t, dir, "main")
	style := func(primary, prop string) {
		testkit.WriteFile(t, filepath.Join(dir, "app.css"), ":root { --color-primary: "+primary+"; --color-white: #fff; --color-on-primary: var(--color-white); --radius-md: 8px; --space-sm: 1rem; --font-body: Inter, Arial; --font-body2: Inter, Arial; --brand-accent: #f60 }", 0o644)
		testkit.WriteFile(t, filepath.Join(dir, "Button.svelte"), "<script>let { "+prop+" } = $props();</script><button/>", 0o644)
	}

	checked(t, board, dir, "[i] DEN-377 links no Penpot design", 0)
	if out, err := run("DEN-377", boardURL); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	style("#3366ff", "variant")
	checked(t, board, dir, "[i] No difference found for DEN-377, but not everything could be compared\n    note: tokens whose values cannot be compared: Text/Body\n", 1) // the comment is the link
	style("#3366ff; --color-primary: #99bbff", "variant")
	checked(t, board, dir, "\n    note: tokens that agree in one definition and not in all (themes are not told apart): color.primary\n", 1)
	style("#ff0000", "size")
	for range 2 {
		checked(t, board, dir, "- token color.primary: design #3366FF, code #ff0000 (app.css)", 2)
	}
	if text := board.Texts("DEN-377")[1]; !strings.Contains(text, "token color.primary: design #3366FF, code #ff0000 (app.css)") || !strings.Contains(text, "prop Button.variant: design ghost|primary, code no such prop: it has size (Button.svelte)") {
		t.Errorf("comment = %q", text)
	}
	srv.Close()
	checked(t, board, dir, "[i] No difference found for DEN-377, but not everything could be read\n    note: Penpot design not read:", 2)

	if out, err := runDesign("check", "DEN-377", "--json"); err != nil || !strings.Contains(out, `"incomplete": true`) {
		t.Errorf("JSON: %v\n%s", err, out)
	}
	if _, err := runDesign("check", "DEN-999"); err == nil {
		t.Error("an unknown ticket was checked")
	}
}

func TestTheCheckSaysThatAllAgreesOnlyWithoutNotes(t *testing.T) {
	for want, rep := range map[string]*drift.Report{
		"[✓] The design DEN-377 links and the code agree\n":                                                        {},
		"[i] No difference found for DEN-377, but not everything could be compared\n    note: one theme differs\n": {Notes: []string{"one theme differs"}},
	} {
		var out bytes.Buffer
		printReport(&out, "DEN-377", rep)
		testkit.Equal(t, "output", out.String(), want)
	}
}
