package canvas

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"Dendrite/pkg/statedir"
	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ui/penpot/design"
)

const (
	fileID   = "f7dcf6aa-eeea-81a8-8009-25867ec1bf36"
	frameID  = "72969042-a33f-4fa6-8812-9d1168198c49"
	frameURL = "http://127.0.0.1:1/#/workspace?file-id=" + fileID + "&board-id=" + frameID
)

// relationsIn points the relation store at a new state directory and returns the store's path.
func relationsIn(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("DENDRITE_STATE_DIR", dir)
	return filepath.Join(dir, "canvas_relations.json")
}

func linkTo(t *testing.T, ac string) design.Link {
	t.Helper()
	l, err := design.ParseURL(frameURL)
	if err != nil {
		t.Fatal(err)
	}
	l.AC = ac
	return l
}

func linksOf(t *testing.T, ticket string) []design.Link {
	t.Helper()
	links, err := NewPenpotUIBridge(nil, "").FrameLinks(ticket)
	if err != nil {
		t.Fatal(err)
	}
	return links
}

func TestLinkFrameKeepsOneEntryForEachTarget(t *testing.T) {
	if err := os.Remove(filepath.Dir(relationsIn(t))); err != nil { // the first link of a project creates its state
		t.Fatal(err)
	}
	if got := linksOf(t, "DEN-1"); got != nil {
		t.Errorf("links before any = %+v", got)
	}
	b := NewPenpotUIBridge(nil, "")
	again := linkTo(t, "AC-1")
	again.URL += "&layout=tokens"
	for _, l := range []design.Link{linkTo(t, "AC-1"), linkTo(t, "AC-2"), again} {
		if err := b.LinkFrame("DEN-1", l); err != nil {
			t.Fatal(err)
		}
	}
	got := linksOf(t, " DEN-1 ")
	if len(got) != 2 || got[0].URL != again.URL || got[0].LinkedAt.IsZero() || got[1].AC != "AC-2" {
		t.Errorf("links = %+v", got)
	}
	if err := b.LinkFrame(" ", again); err != ErrMissingTicketID {
		t.Errorf("no ticket: %v", err)
	}
}

func TestOtherWritersKeepTheFrameLinks(t *testing.T) {
	relationsIn(t)
	longLived := NewPenpotUIBridge(nil, "") // loaded before the link exists, as in a running MCP server
	if err := NewPenpotUIBridge(nil, "").LinkFrame("DEN-1", linkTo(t, "")); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	longLived.SetStoragePath(defaultStorage())
	longLived.relations = map[string]*TicketFeatureRelation{}
	if _, err := longLived.UpdateProjectState(ctx, ProjectStateUpdateRequest{TicketID: "DEN-2", TargetState: "Done"}); err != nil {
		t.Fatal(err)
	}
	if err := longLived.RelateTicketToFeature(ctx, TicketFeatureRelation{TicketID: "DEN-1", FeatureName: "Button"}); err != nil {
		t.Fatal(err)
	}
	if got := linksOf(t, "DEN-1"); len(got) != 1 || got[0].FrameID != frameID {
		t.Errorf("links = %+v", got)
	}
}

func TestAPenpotFrameURLOfARelationIsALink(t *testing.T) {
	relationsIn(t)
	b := NewPenpotUIBridge(nil, "")
	ctx := context.Background()
	for ticket, url := range map[string]string{"DEN-1": frameURL, "DEN-2": ""} { // "" makes the bridge invent a URL
		if err := b.RelateTicketToFeature(ctx, TicketFeatureRelation{TicketID: ticket, FeatureName: "Button", PenpotFrameURL: url}); err != nil {
			t.Fatal(err)
		}
	}
	if got := linksOf(t, "DEN-1"); len(got) != 1 || got[0].FrameID != frameID {
		t.Errorf("links = %+v", got)
	}
	if got := linksOf(t, "DEN-2"); got != nil {
		t.Errorf("an invented URL is no link: %+v", got)
	}
	if err := b.LinkFrame("DEN-1", linkTo(t, "AC-1")); err != nil {
		t.Fatal(err)
	}
	if got := linksOf(t, "DEN-1"); len(got) != 1 || got[0].AC != "AC-1" {
		t.Errorf("the same board is listed twice: %+v", got)
	}
}

func TestADamagedStoreIsReportedAndNotOverwritten(t *testing.T) {
	path := relationsIn(t)
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	b := NewPenpotUIBridge(nil, "")
	if err := b.LinkFrame("DEN-1", linkTo(t, "")); err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("link: %v", err)
	}
	if _, err := b.FrameLinks("DEN-1"); err == nil {
		t.Error("reading a damaged store must fail")
	}
	if data, _ := os.ReadFile(path); string(data) != "{broken" {
		t.Errorf("the store was overwritten: %s", data)
	}
	if d := TicketDesign(context.Background(), "DEN-1"); d == nil || d.Links == nil || strings.Contains(d.Note, "\n") || !strings.Contains(d.Note, "links") {
		t.Errorf("design = %+v", d)
	}
}

func TestTicketDesign(t *testing.T) {
	relationsIn(t)
	t.Setenv("PENPOT_ACCESS_TOKEN", "")
	ctx := context.Background()
	if d := TicketDesign(ctx, "DEN-1"); d != nil {
		t.Errorf("a ticket without a link has no design: %+v", d)
	}
	if err := NewPenpotUIBridge(nil, "").LinkFrame("DEN-1", linkTo(t, "")); err != nil {
		t.Fatal(err)
	}
	if d := TicketDesign(ctx, "DEN-1"); d == nil || !strings.Contains(d.Note, "PENPOT_ACCESS_TOKEN is empty") || !reflect.DeepEqual(d.Links[0].Link, linksOf(t, "DEN-1")[0]) {
		t.Errorf("design = %+v", d)
	}
}

func TestASlowPenpotDoesNotHoldUpTheContext(t *testing.T) {
	relationsIn(t)
	prev := designTimeout
	designTimeout = 100 * time.Millisecond
	t.Cleanup(func() { designTimeout = prev })
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("{")) // the answer starts and never ends
		w.(http.Flusher).Flush()
		<-release
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	t.Setenv("PENPOT_BACKEND_URL", srv.URL)
	t.Setenv("PENPOT_ACCESS_TOKEN", "secret-token")
	if err := NewPenpotUIBridge(nil, "").LinkFrame("DEN-1", linkTo(t, "")); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	d := TicketDesign(context.Background(), "DEN-1")
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the context waited %v", took)
	}
	if d == nil || !strings.Contains(d.Note, "deadline exceeded") || len(d.Links) != 1 {
		t.Errorf("design = %+v", d)
	}
}

func TestProjectLinksAreThoseOfEveryTicket(t *testing.T) {
	t.Setenv("DENDRITE_STATE_DIR", t.TempDir())
	if links, err := ProjectLinks("."); err != nil || len(links) != 0 {
		t.Fatalf("no store: %v, %v", links, err)
	}
	store := statedir.Resolve(relationsPath)
	const file = "f7dcf6aa-eeea-81a8-8009-25867ec1bf36"
	testkit.WriteFile(t, store, `{"B-2":{"penpot_frame_url":"http://p/#/workspace?file-id=`+file+`"},
		"A-1":{"penpot_frame_url":"made up","frame_links":[{"file_id":"linked"}]}}`, 0o644)
	links, err := ProjectLinks(".")
	if err != nil || len(links) != 2 || links[0].FileID != "linked" || links[1].FileID != file {
		t.Fatalf("links = %+v, %v", links, err)
	}
	testkit.WriteFile(t, store, "{", 0o644)
	if _, err := ProjectLinks("."); err == nil {
		t.Error("a damaged store is an error")
	}
}
