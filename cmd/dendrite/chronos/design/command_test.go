package design

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Dendrite/cmd/dendrite/internal/clitest"
	"Dendrite/cmd/dendrite/internal/planecli"
	"Dendrite/pkg/personalcontext/canvas"
	"Dendrite/pkg/planesvc/planetest"
	"Dendrite/pkg/tracker/plane"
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

func run(args ...string) (string, error) {
	var buf bytes.Buffer
	err := clitest.Runner(NewCmd)(context.Background(), &buf, append([]string{"design", "link"}, args...)...)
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
