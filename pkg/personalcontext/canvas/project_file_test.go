package canvas

import (
	"os"
	"path/filepath"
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
