package canvas

import (
	"time"

	"Dendrite/pkg/ui/penpot/design"
)

// projectKey is the entry of the relation store for the Penpot file of the project itself. It is no ticket: the
// back-sync, which writes only to designs that a ticket links, and the list of relations leave it out.
const projectKey = "@project"

// ConnectProject makes the file of link the project's Penpot file, in place of an earlier one.
func ConnectProject(link design.Link) error {
	b := NewPenpotUIBridge(nil, "")
	link.PageID, link.FrameID, link.AC = "", "", ""
	return b.changeStore(func() {
		link.LinkedAt = time.Now().UTC()
		b.relations[projectKey] = &TicketFeatureRelation{TicketID: projectKey, FeatureName: "Penpot file of the project",
			PenpotFrameURL: link.URL, LastSyncedAt: link.LinkedAt, FrameLinks: []design.Link{link}}
	})
}

// ProjectFile is the Penpot file the project is connected to; nil when there is none.
func ProjectFile() (*design.Link, error) {
	relations, err := readRelations(defaultStorage())
	if err != nil {
		return nil, err
	}
	rel := relations[projectKey]
	if rel == nil || len(rel.FrameLinks) == 0 {
		return nil, nil
	}
	return &rel.FrameLinks[0], nil
}
