package backsync

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/rpc"
)

// provenFields are the fields of a component that survive a mod-component change when they are sent back
// (checked against Penpot 2.18). Penpot DROPS fields such as the variant ones when they are left out, and says
// nothing, so a component with any other field is not written.
var provenFields = []string{"annotation", "id", "mainInstanceId", "mainInstancePage", "modifiedAt", "name", "path", "pluginData", "variantId", "variantProperties"}

// fields is one component as Penpot sent it.
type fields map[string]json.RawMessage

func (f fields) annotation() string {
	var text string
	_ = json.Unmarshal(f["annotation"], &text) // absent, or not a text: then there is no text to keep
	return text
}

// document is a design file: what the contract says about it, and its components untouched.
type document struct {
	design design.File
	vern   int
	raw    map[string]fields
}

// edit is a new annotation for one Penpot component.
type edit struct {
	id, name string
	// note is Dendrite's part of annotation.
	note, annotation string
}

// named are the components of the design whose name, without the path, has the key.
func (d *document) named(key string) []design.Component {
	return slices.DeleteFunc(slices.Clone(d.design.Components), func(c design.Component) bool {
		return design.NameKey(c.Name[strings.LastIndex(c.Name, "/")+1:]) != key
	})
}

// ids are the Penpot components behind a component: one for each variant.
func ids(c design.Component) []string {
	if len(c.Variants) == 0 {
		return []string{c.ID}
	}
	out := make([]string, len(c.Variants))
	for i, v := range c.Variants {
		out[i] = v.ID
	}
	return out
}

// annotate is what must change for the design component to describe c. short is true when a designer's text
// leaves no room.
func (d *document) annotate(target design.Component, c component, props []coreclient.ComponentProp) (edits []edit, short bool) {
	for _, id := range ids(target) {
		own, block := split(d.raw[id].annotation())
		note := describe(own, c, props)
		if note == "" {
			short = true
			continue
		}
		if note != block {
			text, _ := join(own, note)
			edits = append(edits, edit{id: id, name: target.Name, note: note, annotation: text})
		}
	}
	return edits, short
}

// clear takes the block out of the design component.
func (d *document) clear(target design.Component) (edits []edit) {
	for _, id := range ids(target) {
		if own, block := split(d.raw[id].annotation()); block != "" {
			edits = append(edits, edit{id: id, name: target.Name, annotation: own})
		}
	}
	return edits
}

// writer reads and writes the linked design files, and no other.
type writer struct {
	client *rpc.Client
	links  []design.Link
}

var errNotLinked = errors.New("no ticket links this design, so it is not touched")

func (w writer) read(ctx context.Context, id string) (*document, error) {
	if !slices.ContainsFunc(w.links, func(l design.Link) bool { return l.FileID == id }) {
		return nil, errNotLinked
	}
	var answer json.RawMessage
	if err := w.client.Call(ctx, "get-file", map[string]any{"id": id}, &answer); err != nil {
		return nil, err
	}
	file, err := design.Parse(answer)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Vern int `json:"vern"`
		Data struct {
			Components map[string]fields `json:"components"`
		} `json:"data"`
	}
	if err := json.Unmarshal(answer, &raw); err != nil {
		return nil, fmt.Errorf("not a Penpot file: %w", err)
	}
	if file.ID != id {
		return nil, fmt.Errorf("Penpot answered with another file (%s)", oneLine(file.ID))
	}
	return &document{design: file, vern: raw.Vern, raw: raw.Data.Components}, nil
}

// write applies the edits in one update, then reads the file again and checks that they, and nothing else about
// those components, changed.
func (w writer) write(ctx context.Context, d *document, edits []edit) error {
	if !slices.ContainsFunc(w.links, func(l design.Link) bool { return l.FileID == d.design.ID }) {
		return errNotLinked
	}
	changes := make([]map[string]any, len(edits))
	for i, e := range edits {
		var err error
		if changes[i], err = d.change(e); err != nil {
			return err
		}
	}
	session := newID()
	lagged, err := w.client.UpdateFile(ctx, rpc.UpdateFileParams{ID: d.design.ID, SessionID: session, Revn: d.design.Revn, Vern: d.vern, Changes: changes})
	if err != nil {
		return err
	}
	if name := editedMeanwhile(lagged, session, edits); name != "" {
		return fmt.Errorf("someone edited %s while it was written: check it in Penpot, that edit may be lost", name)
	}
	after, err := w.read(ctx, d.design.ID)
	if err != nil {
		return fmt.Errorf("written, but not checked: %w", err)
	}
	for _, e := range edits {
		if after.raw[e.id].annotation() != e.annotation || !sameBut(d.raw[e.id], after.raw[e.id]) {
			return fmt.Errorf("%s is not as it was written: check it in Penpot", e.name)
		}
	}
	return nil
}

// change is the whole component with its new annotation.
func (d *document) change(e edit) (map[string]any, error) {
	out := map[string]any{"type": "mod-component"}
	for name, value := range d.raw[e.id] {
		if !slices.Contains(provenFields, name) {
			return nil, fmt.Errorf("%s has the field %q, which this version cannot write safely", e.name, name)
		}
		out[name] = value
	}
	delete(out, "annotation")
	if e.annotation != "" {
		out["annotation"] = e.annotation
	}
	return out, nil
}

// sameBut compares two states of a component apart from the fields a write may change.
func sameBut(before, after fields) bool {
	strip := func(f fields) fields {
		f = maps.Clone(f)
		delete(f, "annotation")
		delete(f, "modifiedAt")
		return f
	}
	return maps.EqualFunc(strip(before), strip(after), func(a, b json.RawMessage) bool { return bytes.Equal(canonicalJSON(a), canonicalJSON(b)) })
}

// canonicalJSON writes a value with sorted keys; Penpot does not keep their order.
func canonicalJSON(raw json.RawMessage) []byte {
	var v any
	_ = json.Unmarshal(raw, &v) // raw was cut out of a valid answer
	out, _ := json.Marshal(v)
	return out
}

// editedMeanwhile names a component that another session changed between the read and the write. Penpot does not
// refuse such a write.
func editedMeanwhile(lagged []rpc.Lagged, session string, edits []edit) string {
	for _, l := range lagged {
		if l.SessionID == session {
			continue
		}
		for _, change := range l.Changes {
			for _, e := range edits {
				if change["id"] == e.id {
					return e.name
				}
			}
		}
	}
	return ""
}

// newID is a random UUID, which Penpot wants for an editing session.
func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // never fails
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
