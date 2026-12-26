package driftcheck_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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
	"Dendrite/pkg/ui/penpot/rpc"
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

// linkedDesigns is a ticket whose links point to the Penpot files one and two, each with the DTCG tokens given for it.
// A file that is taken out of files cannot be read any more.
type linkedDesigns struct {
	t     *testing.T
	dir   string
	files map[string]string
	open  func() (design.Caller, error)
	life  *ticketlock.Lifecycle
	board *planetest.Board
}

func newLinkedDesigns(t *testing.T, one, two string) linkedDesigns {
	t.Helper()
	d := linkedDesigns{t: t, dir: t.TempDir(), files: map[string]string{"one": one, "two": two}}
	d.life, d.board = ticketOn(t)
	testkit.GitInit(t, d.dir, "main")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ask struct{ ID string }
		_ = json.NewDecoder(r.Body).Decode(&ask)
		tokens, there := d.files[ask.ID]
		if !there {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = fmt.Fprintf(w, `{"id":%q,"name":"UI","revn":1,"data":{"tokensLib":{"s":{%s}},"components":{}}}`, ask.ID, tokens)
	}))
	t.Cleanup(srv.Close)
	d.open = func() (design.Caller, error) { return rpc.New(srv.URL, "k", srv.Client()) }
	return d
}

// comment checks the designs against the style sheet and returns the text of the only comment.
func (d linkedDesigns) comment(css string) string {
	d.t.Helper()
	ctx := context.Background()
	testkit.WriteFile(d.t, filepath.Join(d.dir, "a.css"), css, 0o644)
	rep := drift.Check(ctx, d.dir, []design.Link{{FileID: "one"}, {FileID: "two"}}, d.open)
	testkit.Check(d.t, driftcheck.Report(ctx, d.life, "DEN-377", rep))
	got := d.board.Texts("DEN-377")
	testkit.Equal(d.t, "comments", len(got), 1)
	return got[0]
}

func spacing(name, value string) string {
	return fmt.Sprintf(`%q:{"$type":"spacing","$value":%q}`, name, value)
}

const (
	tokenA    = "- token a: design 1, code 2px (a.css)"
	tokenB    = "- token b: design 1, code 2px (a.css)"
	isPartial = "This list is incomplete"
	earlier   = "Listed by an earlier check and not compared this time:"
)

func TestAnIncompleteCommentSaysSoAndKeepsTheKnownDrift(t *testing.T) {
	d := newLinkedDesigns(t, spacing("a", "1"), spacing("b", "1"))
	const both = ":root { --a: 2px; --b: 2px }"
	all := d.comment(both)
	testkit.Contains(t, all, tokenA, tokenB)
	testkit.NotContains(t, all, isPartial)

	two := d.files["two"]
	delete(d.files, "two")
	_, kept, found := strings.Cut(d.comment(both), earlier)
	if !found || !strings.Contains(kept, tokenB) || strings.Contains(kept, tokenA) {
		t.Errorf("only b was not compared again: %q", kept)
	}
	testkit.Contains(t, d.comment(":root { --a: 3px; --b: 2px }"), "- token a: design 1, code 3px (a.css)", isPartial, tokenB)
	testkit.Contains(t, d.comment(":root { --a: 1px; --b: 2px }"), tokenB) // no difference is left in what was read

	d.files["two"] = two
	testkit.Equal(t, "readable again", strings.Contains(d.comment(both), isPartial), false)
	delete(d.files, "two")
	partial := d.comment(both)
	d.board.Fail("PATCH", 0) // nothing changed, so the comment is not edited
	testkit.Equal(t, "the same again", d.comment(both), partial)
}

// Token a agrees in the file that is read; the difference that was known came from the other file.
func TestATokenOfAnUnreadFileIsNotTakenForSolved(t *testing.T) {
	d := newLinkedDesigns(t, spacing("a", "2")+","+spacing("c", "1"), spacing("a", "1"))
	const css = ":root { --a: 2px; --c: 5px }"
	testkit.Contains(t, d.comment(css), tokenA)
	delete(d.files, "two")
	testkit.Contains(t, d.comment(css), "- token c: ", earlier, tokenA)
}

// The names of x collide, so no check is complete. What was compared and is right now must leave the list all the same.
func TestASolvedDifferenceLeavesAnIncompleteList(t *testing.T) {
	d := newLinkedDesigns(t, spacing("a", "1")+","+spacing("b", "1")+","+spacing("xyz", "1"), "")
	const collide = "; --x-yz: 1px; --xy-z: 2px }"
	testkit.Contains(t, d.comment(":root { --a: 2px; --b: 2px"+collide), tokenA, tokenB, isPartial)
	testkit.NotContains(t, d.comment(":root { --a: 1px; --b: 2px"+collide), "token a:", earlier)
	testkit.Contains(t, d.comment(":root { --a: 2px; --xyz: 9px }"), "- token xyz: design 1, code 9px (a.css)")
	testkit.Contains(t, d.comment(":root { --a: 2px"+collide), earlier, "- token xyz: design 1, code 9px (a.css)")
}

// asPlaneStores is the HTML of a comment as the self-hosted Plane keeps it: quotes are written out, a break is closed
// and the paragraph has a class.
func asPlaneStores(html string) string {
	return strings.NewReplacer("&#34;", `"`, "&#39;", "'", "<br>", "<br />", "<p>", `<p class="editor-paragraph-block">`).Replace(html)
}

// The lines that are kept are read back from the comment. They must come back as they were written, whatever a value
// holds and however Plane stores it, or the comment would change with every check.
func TestTheKeptLinesAreTheOnesPlaneStored(t *testing.T) {
	const special = `- token b: design "Inter" <A&B> &lt; 'q', code "x" & <y> 'z' (a.css)`
	two, css := `"b":{"$type":"other","$value":"\"Inter\" <A&B> &lt; 'q'"}`, `:root { --a: 2px; --b: "x" & <y> 'z'`
	for i := 1; i <= 45; i++ {
		two += "," + spacing(fmt.Sprintf("t%02d", i), "1")
		css += fmt.Sprintf("; --t%02d: 2px", i)
	}
	d := newLinkedDesigns(t, spacing("a", "1"), two)
	d.board.StoreAs(asPlaneStores)
	all := d.comment(css + " }")
	testkit.Contains(t, all, "differ in 47 place(s)", tokenA, special, "- token t38: ", "- and 7 more")
	testkit.NotContains(t, all, "- token t39: ")

	delete(d.files, "two")
	head, kept, _ := strings.Cut(d.comment(css+" }"), earlier)
	testkit.Contains(t, head, "differ in 1 place(s)", tokenA, isPartial)
	testkit.Contains(t, kept, special, "- token t38: design 1, code 2px (a.css)")
	testkit.NotContains(t, kept, "token a:", "more") // what the first list did not name cannot be kept
	testkit.Equal(t, "kept lines", strings.Count(kept, " - token "), 39) // the text of a stand-in comment has a space for a break

	partial := d.comment(css + " }")
	d.board.Fail("PATCH", 0) // the same check reads its own lines back and finds nothing to edit
	testkit.Equal(t, "the same again", d.comment(css+" }"), partial)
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
