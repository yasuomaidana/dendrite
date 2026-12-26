// Package drift compares the Penpot design a ticket links with the code of a working copy: design tokens with the
// CSS custom properties, and the variant properties of components with the props of the Svelte and React files.
// docs/specs/penpot/README.md says what counts as drift. What cannot be read or compared is a note, never drift.
package drift

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"Dendrite/pkg/ui/penpot"
	"Dendrite/pkg/ui/penpot/design"
)

// Difference is one token or prop whose design and code disagree.
type Difference struct {
	Kind   string `json:"kind"` // token or prop
	Name   string `json:"name"` // color.primary, or Button.variant
	Design string `json:"design"`
	Code   string `json:"code"`
}

func (d Difference) String() string {
	return fmt.Sprintf("%s %s: design %s, code %s", d.Kind, d.Name, d.Design, d.Code)
}

// Report is the outcome of one check.
type Report struct {
	Differences []Difference `json:"differences"`
	// Notes say in one line each what was not compared and why.
	Notes []string `json:"notes,omitempty"`
	// Incomplete means that a part of the design or of the code could not be read, so no difference proves nothing.
	Incomplete bool `json:"incomplete,omitempty"`

	dir string // left out of the paths in notes
	// compared are the tokens and props this check says something about ("token color.primary").
	compared []string
	// designUnread means that a linked design is missing, and nothing says which names were in it.
	designUnread bool
}

// readTimeout bounds reading the designs of one ticket.
var readTimeout = 10 * time.Second

// maxListed bounds the differences a summary lists.
const maxListed = 40

// Check compares the designs the links point to with the code in dir. It is nil when nothing is linked, and
// never fails: what could not be read is said in a note.
func Check(ctx context.Context, dir string, links []design.Link, open func() (design.Caller, error)) *Report {
	if len(links) == 0 {
		return nil
	}
	rep := &Report{dir: dir}
	wanted := rep.readDesigns(ctx, links, open)
	if len(wanted) == 0 {
		return rep
	}
	src, err := readCode(ctx, dir)
	if err != nil {
		rep.unread("the code was not read: %s", err)
		return rep
	}
	for _, err := range src.unread {
		rep.unread("the code was not read completely: %s", err)
	}
	c := comparison{src: src, rep: rep, design: map[string]string{}, code: map[string]string{}}
	c.tokens(wanted)
	c.components(wanted)
	c.unclearNames()
	rep.Differences = c.differences()
	rep.compared = c.compared()
	return rep
}

func (r *Report) unread(format string, err error) {
	r.Incomplete = true
	text := strings.ReplaceAll(fmt.Sprintf(format, err), r.dir+string(filepath.Separator), "")
	r.Notes = append(r.Notes, design.OneLine(text))
}

// linked is what the links of a ticket point to in one Penpot file.
type linked struct {
	file       design.File
	tokens     []string // names, each once
	components []design.Component
}

// readDesigns reads every linked Penpot file once.
func (r *Report) readDesigns(ctx context.Context, links []design.Link, open func() (design.Caller, error)) []*linked {
	const failed = "Penpot design not read: %s"
	caller, err := open()
	if err != nil {
		r.designUnread = true
		r.unread(failed, err)
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	var out []*linked
	files := map[string]*linked{}
	for _, l := range links {
		in, seen := files[l.FileID]
		if !seen {
			file, err := design.Read(ctx, caller, l.FileID)
			if err != nil {
				r.designUnread = true
				r.unread(failed, err)
			} else {
				in = &linked{file: file}
				out = append(out, in)
			}
			files[l.FileID] = in
		}
		if in == nil {
			continue
		}
		if err := in.add(l); err != nil {
			r.designUnread = true
			r.unread(failed, err)
		}
	}
	return out
}

// add takes in the tokens and components of one more link to the file.
func (in *linked) add(l design.Link) error {
	tokens, components, err := in.file.Linked(l)
	for _, t := range tokens {
		if !slices.Contains(in.tokens, t.Name) {
			in.tokens = append(in.tokens, t.Name)
		}
	}
	for _, c := range components {
		if !slices.ContainsFunc(in.components, func(have design.Component) bool { return have.ID == c.ID }) {
			in.components = append(in.components, c)
		}
	}
	return err
}

// comparison collects the value of every compared token ("token color.primary") and prop ("prop Button.size") on
// both sides. A pair that agrees holds the same text twice; one the code does not define is absent from code.
type comparison struct {
	src          code
	rep          *Report
	design, code map[string]string
	// unclear are the names of the design that may be more than one name of the code.
	unclear []string
	// dangling are the tokens whose value in the code is a var() of a property the code does not define.
	dangling []string
}

// add records a pair. The same name in two Penpot files keeps the one that differs.
func (c *comparison) add(key, designed, coded string) {
	if have, ok := c.design[key]; ok && c.code[key] != have {
		return
	}
	c.design[key], c.code[key] = designed, coded
}

// differences are the pairs that disagree, props first, by name.
func (c *comparison) differences() []Difference {
	diff := penpot.Diff(c.design, c.code, "")
	for _, key := range diff.RemovedTokens {
		diff.ChangedTokens[key] = "not defined"
	}
	out := make([]Difference, 0, len(diff.ChangedTokens))
	for key, coded := range diff.ChangedTokens {
		kind, name, _ := strings.Cut(key, " ")
		out = append(out, Difference{Kind: kind, Name: design.OneLine(name), Design: design.OneLine(c.design[key]), Code: design.OneLine(coded)})
	}
	slices.SortFunc(out, func(a, b Difference) int { return strings.Compare(a.Kind+" "+a.Name, b.Kind+" "+b.Name) })
	return out
}

// compared are the names this check has a result for. While a linked design is missing, agreement proves nothing: the
// missing file may define the same name with another value.
func (c *comparison) compared() (out []string) {
	for key, designed := range c.design {
		if coded, ok := c.code[key]; !c.rep.designUnread || !ok || coded != designed {
			kind, name, _ := strings.Cut(key, " ")
			out = append(out, kind+" "+design.OneLine(name)) // as in Difference
		}
	}
	return out
}

// Fingerprint names the set of differences, whatever the notes.
func (r *Report) Fingerprint() string {
	sum := sha256.New()
	for _, d := range r.Differences {
		fmt.Fprintf(sum, "%q\n", []string{d.Kind, d.Name, d.Design, d.Code})
	}
	return hex.EncodeToString(sum.Sum(nil)[:6])
}

// Summary lists the differences, one a line; empty when there are none.
func (r *Report) Summary() string {
	if len(r.Differences) == 0 {
		return ""
	}
	lines := []string{fmt.Sprintf("The Penpot design and the code differ in %d place(s):", len(r.Differences))}
	for i, d := range r.Differences {
		if i == maxListed {
			lines = append(lines, fmt.Sprintf("- and %d more", len(r.Differences)-maxListed))
			break
		}
		lines = append(lines, "- "+d.String())
	}
	return strings.Join(lines, "\n")
}
