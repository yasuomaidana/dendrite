package canvas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"Dendrite/pkg/statedir"
	"Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/rpc"
)

// designTimeout bounds reading the designs of one ticket, so a slow Penpot does not hold up its context.
var designTimeout = 10 * time.Second

// relationsPath is the relation store of a repository.
var relationsPath = filepath.Join(".dendrite", "canvas_relations.json")

// defaultStorage is where a project keeps its relations.
func defaultStorage() string {
	return statedir.Resolve(relationsPath)
}

// readRelations reads a relation store; one that does not exist is empty.
func readRelations(path string) (map[string]*TicketFeatureRelation, error) {
	out := map[string]*TicketFeatureRelation{}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &out)
	}
	if err != nil {
		return nil, fmt.Errorf("read the design links in %s: %w", path, err)
	}
	return out, nil
}

// keepFrameLinksLocked takes over the frame links on disk before a save: another process may have added them
// after this bridge loaded.
func (b *PenpotUIBridge) keepFrameLinksLocked() {
	disk, _ := readRelations(b.storagePath) // a damaged store has nothing to keep
	for ticket, rel := range disk {
		if len(rel.FrameLinks) == 0 {
			continue
		}
		if mine, ok := b.relations[ticket]; ok {
			mine.FrameLinks = rel.FrameLinks
		} else {
			b.relations[ticket] = rel
		}
	}
}

// LinkFrame attaches a Penpot board or file to a ticket. The same target for the same criterion replaces the
// earlier link. Unlike the other writers it fails when the store cannot be read or written.
func (b *PenpotUIBridge) LinkFrame(ticketID string, link design.Link) error {
	ticketID = strings.TrimSpace(ticketID)
	if ticketID == "" {
		return ErrMissingTicketID
	}
	return b.changeStore(func() {
		link.LinkedAt = time.Now().UTC()
		rel, ok := b.relations[ticketID]
		if !ok {
			rel = &TicketFeatureRelation{TicketID: ticketID, FeatureName: ticketID, PenpotFrameID: link.FrameID, PenpotFrameURL: link.URL, LastSyncedAt: link.LinkedAt}
			b.relations[ticketID] = rel
		}
		rel.addFrameLink(link)
	})
}

// changeStore reads the store as it is now, lets change edit the relations, and writes them back. It fails, and
// writes nothing, when the store cannot be read.
func (b *PenpotUIBridge) changeStore(change func()) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.storagePath == "" {
		b.storagePath = defaultStorage()
	}
	return b.alone(func() error {
		relations, err := readRelations(b.storagePath)
		if err != nil {
			return err
		}
		b.relations = relations
		change()
		return b.writeLocked()
	})
}

func (r *TicketFeatureRelation) addFrameLink(link design.Link) {
	for i, have := range r.FrameLinks {
		if have.SameTarget(link) {
			r.FrameLinks[i] = link
			return
		}
	}
	r.FrameLinks = append(r.FrameLinks, link)
}

// FrameLinks are the Penpot boards and files attached to a ticket, read from the store as it is now. The
// frame URL of a relation counts too when it is a real Penpot link and not one the bridge made up.
func (b *PenpotUIBridge) FrameLinks(ticketID string) ([]design.Link, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	relations, err := readRelations(b.storagePath)
	if err != nil {
		return nil, err
	}
	rel, ok := relations[strings.TrimSpace(ticketID)]
	if !ok {
		return nil, nil
	}
	return rel.links(), nil
}

// links are the frame links of a relation and its own frame URL, when that is a real Penpot link.
func (r *TicketFeatureRelation) links() []design.Link {
	own, err := design.ParseURL(r.PenpotFrameURL)
	if err != nil {
		return r.FrameLinks
	}
	for _, l := range r.FrameLinks {
		if l.FileID == own.FileID && l.FrameID == own.FrameID {
			return r.FrameLinks
		}
	}
	own.LinkedAt = r.LastSyncedAt
	return append(r.FrameLinks, own)
}

// ProjectLinks are the Penpot boards and files linked by any ticket of the repository that contains dir.
func ProjectLinks(dir string) ([]design.Link, error) {
	relations, err := readRelations(statedir.ResolveIn(dir, relationsPath))
	if err != nil {
		return nil, err
	}
	delete(relations, projectKey)
	var out []design.Link
	for _, ticket := range slices.Sorted(maps.Keys(relations)) {
		out = append(out, relations[ticket].links()...)
	}
	return out, nil
}

// TicketDesign is the design linked to a ticket: nil, without a call to Penpot, when nothing is linked. What
// cannot be read is said in a note.
func TicketDesign(ctx context.Context, ticketID string) *design.Context {
	links, err := NewPenpotUIBridge(nil, "").FrameLinks(ticketID)
	if err != nil {
		return design.Unavailable(err)
	}
	ctx, cancel := context.WithTimeout(ctx, designTimeout)
	defer cancel()
	return design.Load(ctx, links, func() (design.Caller, error) { return rpc.NewFromEnv() })
}
