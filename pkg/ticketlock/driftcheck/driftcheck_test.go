package driftcheck_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Dendrite/pkg/personalcontext/canvas"
	"Dendrite/pkg/planesvc"
	"Dendrite/pkg/planesvc/planetest"
	"Dendrite/pkg/sidecar"
	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ticketlock"
	"Dendrite/pkg/ticketlock/driftcheck"
	"Dendrite/pkg/tracker/plane"
	"Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/drift"
)

func TestMain(m *testing.M) { planetest.Main(m) }

// ticketOn is a lifecycle on a Plane board that holds DEN-377.
func ticketOn(t *testing.T) (*ticketlock.Lifecycle, *planetest.Board) {
	t.Helper()
	board := planetest.NewBoard(t, map[string]string{"DEN-377": "In Progress"})
	client := testkit.Build(t, func() (*plane.Client, error) {
		return plane.NewClient(plane.Config{BaseURL: board.URL, WorkspaceSlug: planetest.BoardWorkspace, ProjectID: planetest.BoardProject, DirectToken: "k"}, board.Client())
	})
	svc := planesvc.New(sidecar.DefaultLocator())
	t.Cleanup(func() { _ = svc.Close() })
	none := func(string) string { return "" }
	return &ticketlock.Lifecycle{Board: ticketlock.Board{Svc: svc, Client: client}, Store: ticketlock.NewStoreAt(t.TempDir()), Dir: t.TempDir(), Branch: none, Head: none}, board
}

func driftOf(code string) *drift.Report {
	return &drift.Report{Differences: []drift.Difference{{Kind: "token", Name: "color.primary", Design: "#3366FF", Code: code}}}
}

func TestReportKeepsOneComment(t *testing.T) {
	l, board := ticketOn(t)
	agree, unread := &drift.Report{}, &drift.Report{Incomplete: true, Notes: []string{"Penpot is down"}}
	for _, step := range []struct {
		name string
		rep  *drift.Report
		want string // what the only comment says; empty for no comment
	}{
		{"no drift, no comment", agree, ""},
		{"nothing read, no comment", unread, ""},
		{"the first drift", driftOf("#ff0000 (a.css)"), "- token color.primary: design #3366FF, code #ff0000 (a.css)"},
		{"the same drift", driftOf("#ff0000 (a.css)"), "code #ff0000 (a.css)"},
		{"another drift", driftOf("a & b"), "code a & b"},
		{"an unread design proves nothing", unread, "code a & b"},
		{"the drift is gone", agree, "No difference between the Penpot design and the code is found any more."},
		{"the drift is back", driftOf("#000 (a.css)"), "code #000"},
	} {
		testkit.Check(t, driftcheck.Report(context.Background(), l, "DEN-377", step.rep))
		if got := board.Texts("DEN-377"); len(got) > 1 || !strings.Contains(strings.Join(got, ""), step.want) || (step.want == "") != (len(got) == 0) {
			t.Errorf("%s: comments = %q, want %q", step.name, got, step.want)
		}
	}
}

func TestReportLeavesTheSameDriftAlone(t *testing.T) {
	l, board := ticketOn(t)
	board.AddComment("DEN-377", "<p>as [dendrite:drift 00] says</p>") // a quote is not the comment to keep
	testkit.Check(t, driftcheck.Report(context.Background(), l, "DEN-377", driftOf("<b>1</b>")))
	if got := board.Comments("DEN-377"); len(got) != 2 || !strings.Contains(got[1].HTML, "&lt;b&gt;") {
		t.Errorf("want a new comment with escaped text: %+v", got)
	}
	board.Fail("PATCH", 0) // an edit fails, so the second report must not try one
	testkit.Check(t, driftcheck.Report(context.Background(), l, "DEN-377", driftOf("<b>1</b>")))
	if err := driftcheck.Report(context.Background(), l, "DEN-377", driftOf("2")); err == nil || !strings.Contains(err.Error(), "update the drift comment of DEN-377") {
		t.Errorf("edit: %v", err)
	}
	board.Fail("comments/", 0)
	if err := driftcheck.Report(context.Background(), l, "DEN-377", driftOf("2")); err == nil || !strings.Contains(err.Error(), "read the comments of DEN-377") {
		t.Errorf("read: %v", err)
	}
}

func TestLinkedReadsTheLinksOfTheTicket(t *testing.T) {
	ctx, state := context.Background(), t.TempDir()
	t.Setenv("DENDRITE_STATE_DIR", state)
	t.Setenv("PENPOT_ACCESS_TOKEN", "")
	if rep := driftcheck.Linked(ctx, t.TempDir(), "DEN-1"); rep != nil {
		t.Errorf("nothing linked: %+v", rep)
	}
	testkit.Check(t, canvas.NewPenpotUIBridge(nil, "").LinkFrame("DEN-1", design.Link{FileID: "f"}))
	if rep := driftcheck.Linked(ctx, t.TempDir(), "DEN-1"); rep == nil || !strings.Contains(rep.Notes[0], "PENPOT_ACCESS_TOKEN is empty") {
		t.Errorf("no token: %+v", rep)
	}
	testkit.Check(t, os.WriteFile(filepath.Join(state, "canvas_relations.json"), []byte("{broken"), 0o600))
	if rep := driftcheck.Linked(ctx, t.TempDir(), "DEN-1"); rep == nil || !rep.Incomplete || !strings.Contains(rep.Notes[0], "links not read") {
		t.Errorf("damaged store: %+v", rep)
	}
}
