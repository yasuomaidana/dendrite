// Package backsync shows in Penpot which components of a UI library are implemented and with which props. It
// writes one marked block into the annotation of the component, and only in design files that a ticket links.
// docs/specs/penpot/README.md describes the block and the write format.
package backsync

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/rpc"
)

// Options say what to compare and whether to write.
type Options struct {
	// Root is the working copy, Library the directory of the UI library in it (empty: all of it).
	Root, Library string
	// Links are the designs the project's tickets link. No other file is read or written.
	Links []design.Link
	// Write lets the run change Penpot. Without it the run only reports, and leaves no trace.
	Write bool
	// StatePath is where a writing run remembers what Penpot already shows.
	StatePath string
	Open      func() (*rpc.Client, error)
	// AnswerLimit is how long a run waits for the first sign of life from Penpot (0: 3 seconds).
	AnswerLimit time.Duration
}

// Update is a new text for the code block of one component; an empty Note takes the block away.
type Update struct {
	File      string `json:"file"`
	Component string `json:"component"`
	Note      string `json:"note,omitempty"`
}

// Report is the outcome of a run.
type Report struct {
	Written  bool     `json:"written"`
	Updates  []Update `json:"updates,omitempty"`
	Notes    []string `json:"notes,omitempty"`
	Failures []string `json:"failures,omitempty"`
}

func (r *Report) fail(format string, args ...any) {
	r.Failures = append(r.Failures, oneLine(fmt.Sprintf(format, args...)))
}

// note adds a remark once, however many designs it is true for.
func (r *Report) note(format string, args ...any) {
	if text := oneLine(fmt.Sprintf(format, args...)); !slices.Contains(r.Notes, text) {
		r.Notes = append(r.Notes, text)
	}
}

// oneLine keeps text that may come from Penpot on one line.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Run brings the linked designs up to date with the library. It returns nil when nothing is linked, and never
// fails: a design that could not be updated is reported and tried again on the next run.
func Run(ctx context.Context, o Options) *Report {
	files := linkedFiles(o.Links)
	if len(files) == 0 {
		return nil
	}
	rep := &Report{Written: o.Write}
	lib, err := readLibrary(ctx, o.Root, o.Library)
	if err != nil {
		rep.fail("the UI library was not read: %s", err)
		return rep
	}
	for _, names := range lib.ambiguous {
		rep.note("left alone, several files define it: %s", names)
	}
	s := syncer{ctx: ctx, opts: o, lib: lib, rep: rep, done: loadState(o.StatePath)}
	for _, id := range files {
		if err := s.file(id); err != nil {
			rep.fail("design %s: %s; it is tried again on the next run", id, err)
		}
	}
	if o.Write {
		if err := s.done.save(o.StatePath); err != nil {
			rep.fail("what was written was not remembered: %s", err)
		}
	}
	return rep
}

// linkedFiles are the ids of the linked design files, sorted.
func linkedFiles(links []design.Link) []string {
	ids := map[string]bool{}
	for _, l := range links {
		ids[l.FileID] = true
	}
	return slices.Sorted(maps.Keys(ids))
}

// syncer is one run.
type syncer struct {
	ctx  context.Context
	opts Options
	lib  *library
	rep  *Report
	done state

	client    *rpc.Client
	clientErr error
}

// answerLimit is the default of Options.AnswerLimit.
const answerLimit = 3 * time.Second

// penpot opens the client for the first design and asks for a sign of life, so that a Penpot that hangs holds the
// merge up once and shortly. Its answer, good or bad, counts for the designs after it.
func (s *syncer) penpot() (*rpc.Client, error) {
	if s.client == nil && s.clientErr == nil {
		s.client, s.clientErr = s.connect()
	}
	return s.client, s.clientErr
}

func (s *syncer) connect() (*rpc.Client, error) {
	client, err := s.opts.Open()
	if err != nil {
		return nil, err
	}
	limit := cmp.Or(s.opts.AnswerLimit, answerLimit)
	ctx, cancel := context.WithTimeout(s.ctx, limit)
	defer cancel()
	if _, err := client.GetProfile(ctx); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("Penpot did not answer within %s", limit)
		}
		return nil, err
	}
	return client, nil
}

// file updates one design file. Penpot is asked only when the code of a component changed since the last run.
func (s *syncer) file(id string) error {
	known := s.done[id]
	changed, missing := s.lib.since(known)
	gone, err := s.reallyGone(missing, known)
	if err != nil {
		return err
	}
	if len(changed)+len(gone) == 0 {
		return nil
	}
	client, err := s.penpot()
	if err != nil {
		return err
	}
	w := writer{client: client, links: s.opts.Links}
	doc, err := w.read(s.ctx, id)
	if err != nil {
		return err
	}
	next := map[string]shown{}
	maps.Copy(next, known)
	edits, err := s.compare(doc, changed, next)
	if err != nil {
		return err
	}
	edits = append(edits, s.takeAway(doc, gone, next)...)
	if s.opts.Write && len(edits) > 0 {
		if err := w.write(s.ctx, doc, edits); err != nil {
			return err
		}
	}
	s.report(doc, edits)
	s.done[id] = next
	return nil
}

// takeAway lists the edits that clear the components that are gone, and strikes them from next. One the design has
// twice stays as it is, and stays open for the next run.
func (s *syncer) takeAway(doc *document, gone []string, next map[string]shown) (edits []edit) {
	for _, key := range gone {
		groups := doc.named(key)
		if len(groups) > 1 {
			s.severalInDesign(groups, next[key].Name)
			continue
		}
		for _, group := range groups {
			edits = append(edits, doc.clear(group)...)
		}
		delete(next, key)
	}
	return edits
}

// compare lists the edits for the changed components and signs the ones found in the design into next.
func (s *syncer) compare(doc *document, changed []string, next map[string]shown) (edits []edit, err error) {
	for _, key := range changed {
		found, err := s.edits(doc, key, &edits)
		if err != nil {
			return nil, err
		}
		if found {
			c := s.lib.components[key]
			next[key] = shown{Name: c.Name, Sign: c.Sign}
		}
	}
	return edits, nil
}

// edits adds what must change for one component of the code. It is false when the design has no such component,
// or none that can be told apart: then the component stays open for the next run.
func (s *syncer) edits(doc *document, key string, out *[]edit) (bool, error) {
	c := s.lib.components[key]
	groups := doc.named(key)
	switch len(groups) {
	case 0:
		return false, nil
	case 1:
	default:
		s.severalInDesign(groups, c.Name)
		return false, nil
	}
	props, err := s.lib.props(s.ctx, c)
	if err != nil {
		return false, err
	}
	edits, short := doc.annotate(groups[0], c, props)
	if short {
		s.rep.note("no room beside the designer's own annotation: %s", c.Name)
	}
	*out = append(*out, edits...)
	return true, nil
}

func (s *syncer) severalInDesign(groups []design.Component, name string) {
	s.rep.note("left alone, the design has %d components of that name: %s", len(groups), name)
}

// report lists the edits by component: the variants of one component get the same text.
func (s *syncer) report(doc *document, edits []edit) {
	for _, e := range edits {
		u := Update{File: oneLine(doc.design.Name), Component: oneLine(e.name), Note: e.note}
		if !slices.Contains(s.rep.Updates, u) {
			s.rep.Updates = append(s.rep.Updates, u)
		}
	}
}

// WriteText prints the report; nothing when there is nothing to say.
func (r *Report) WriteText(w io.Writer) {
	if r == nil {
		return
	}
	verb := "would show"
	if r.Written {
		verb = "shows"
	}
	for _, u := range r.Updates {
		text := oneLine(u.Note)
		if text == "" {
			text = "no code any more"
		}
		fmt.Fprintf(w, "[+] Penpot %s in %s, %s: %s\n", verb, u.File, u.Component, text)
	}
	if len(r.Updates) > 0 && !r.Written {
		fmt.Fprintln(w, "[i] Dry run: nothing was written. `dendrite directive set penpot.sync=true` turns writing on.")
	}
	for _, n := range r.Notes {
		fmt.Fprintf(w, "[i] Penpot: %s\n", n)
	}
	for _, f := range r.Failures {
		fmt.Fprintf(w, "[!] Penpot: %s\n", f)
	}
}
