package canvas

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ui/penpot/design"
)

// projectFile is the connected file, which must be readable.
func projectFile(t *testing.T) *design.Link {
	t.Helper()
	return testkit.Build(t, ProjectFile)
}

func TestAProjectIsConnectedToOneFile(t *testing.T) {
	relationsIn(t)
	if got := projectFile(t); got != nil {
		t.Fatalf("connected before any connect: %+v", got)
	}
	link := linkTo(t, "AC-1")
	testkit.Check(t, ConnectProject(link))
	got := projectFile(t)
	testkit.Equal(t, "file", got.FileID, fileID)
	testkit.Equal(t, "link", got.URL, frameURL)
	testkit.Equal(t, "only the file counts", got.PageID+got.FrameID+got.AC, "")
	testkit.Equal(t, "dated", got.LinkedAt.IsZero(), false)

	link.FileID = "00000000-0000-4000-8000-000000000001"
	testkit.Check(t, ConnectProject(link))
	testkit.Equal(t, "a second connect replaces the first", projectFile(t).FileID, link.FileID)
}

// The back-sync writes only to a design that a ticket links, so connecting a project must not give it one.
func TestTheConnectedFileIsNoTicket(t *testing.T) {
	relationsIn(t)
	testkit.Check(t, ConnectProject(linkTo(t, "")))
	links := testkit.Build(t, func() ([]design.Link, error) { return ProjectLinks(t.TempDir()) })
	testkit.Equal(t, "links of tickets", len(links), 0)
	testkit.Equal(t, "listed relations", len(NewPenpotUIBridge(nil, "").ListTicketRelations()), 0)
	testkit.Equal(t, "designs of a ticket without a link", len(linksOf(t, "DEN-1")), 0)

	testkit.Check(t, NewPenpotUIBridge(nil, "").LinkFrame("DEN-1", linkTo(t, "")))
	testkit.Equal(t, "the connection survives a ticket link", projectFile(t).FileID, fileID)
	testkit.Equal(t, "listed relations", len(NewPenpotUIBridge(nil, "").ListTicketRelations()), 1)
}

func TestADamagedStoreIsNotOverwritten(t *testing.T) {
	store := relationsIn(t)
	testkit.WriteFile(t, store, "{broken", 0o600)
	if _, err := ProjectFile(); err == nil {
		t.Error("a damaged store was read")
	}
	if err := ConnectProject(linkTo(t, "")); err == nil {
		t.Error("a damaged store was overwritten")
	}
	data, _ := os.ReadFile(filepath.Clean(store))
	testkit.Equal(t, "store", string(data), "{broken")
}

// Two sessions may connect, link boards and relate features at the same time. Each bridge stands for one process.
func TestWritersAtTheSameTimeLoseNoLink(t *testing.T) {
	relationsIn(t)
	const writers = 12
	stale := NewPenpotUIBridge(nil, "") // it loaded the store before anybody wrote
	stale.SetStoragePath(defaultStorage())
	errs := make(chan error, 3*writers)
	var wg sync.WaitGroup
	for i := range writers {
		ticket := fmt.Sprintf("DEN-%d", i)
		wg.Go(func() { errs <- ConnectProject(linkTo(t, "")) })
		wg.Go(func() { errs <- NewPenpotUIBridge(nil, "").LinkFrame(ticket, linkTo(t, "")) })
		wg.Go(func() {
			errs <- stale.RelateTicketToFeature(t.Context(), TicketFeatureRelation{TicketID: "UI-1", FeatureName: "Button"})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		testkit.Check(t, err)
	}
	testkit.Equal(t, "connected file", projectFile(t).FileID, fileID)
	for i := range writers {
		ticket := fmt.Sprintf("DEN-%d", i)
		testkit.Equal(t, "links of "+ticket, len(linksOf(t, ticket)), 1)
	}
}

func TestAStoreThatCannotBeLockedIsAnError(t *testing.T) {
	store := relationsIn(t)
	testkit.Check(t, os.Mkdir(store+".lock", 0o755))
	err := ConnectProject(linkTo(t, ""))
	if err == nil {
		t.Fatal("connected without the lock")
	}
	testkit.Contains(t, err.Error(), "canvas_relations.json.lock")
}
