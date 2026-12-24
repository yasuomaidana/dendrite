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
	out, err := run("den-377", boardURL, "--ac", "1")
	if err != nil || !strings.Contains(out, "[✓] Linked the Penpot board to DEN-377 [AC-1]") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if out, err = run("DEN-377", strings.Split(boardURL, "&")[0]); err != nil || !strings.Contains(out, "Linked the Penpot file to DEN-377\n") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	links, err := canvas.NewPenpotUIBridge(nil, "").FrameLinks("DEN-377")
	if err != nil || len(links) != 2 || links[0].AC != "AC-1" || links[0].URL != boardURL || links[1].AC != "" {
		t.Errorf("links = %+v, %v", links, err)
	}
	if texts := strings.Join(board.Texts("DEN-377"), "\n"); !strings.Contains(texts, "[dendrite:note] Penpot board linked to [AC-1]: http://localhost:9000/#/workspace?file-id=") {
		t.Errorf("comments = %s", texts)
	}
}

func TestLinkRefusesWhatItCannotAttach(t *testing.T) {
	board := boardWithTicket(t)
	for want, args := range map[string][]string{
		"not a Penpot":  {"DEN-377", "http://localhost/x"},
		"has no [AC-2]": {"DEN-377", boardURL, "--ac", "2"},
		"DEN-999":       {"DEN-999", boardURL},
	} {
		if out, err := run(args...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: err = %v\n%s", args, err, out)
		}
	}
	if len(board.Texts("DEN-377")) != 0 {
		t.Error("a refused link was announced")
	}
	board.Fail("comments/", 0)
	if _, err := run("DEN-377", boardURL); err == nil || !strings.Contains(err.Error(), "the link is stored, but") {
		t.Errorf("a failed comment: %v", err)
	}
	store := filepath.Join(os.Getenv("DENDRITE_STATE_DIR"), "canvas_relations.json")
	if err := os.WriteFile(store, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := run("DEN-377", boardURL); err == nil || !strings.Contains(err.Error(), store) {
		t.Errorf("a damaged store: %v", err)
	}
	setClient(t, nil, errors.New("no key"))
	if _, err := run("DEN-377", boardURL); err == nil || !strings.Contains(err.Error(), "no key") {
		t.Errorf("no client: %v", err)
	}
}
