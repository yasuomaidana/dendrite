package design

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"

	"Dendrite/pkg/ui/penpot/rpc"
)

// Context is the design an agent gets with a ticket.
type Context struct {
	Links []LinkedDesign `json:"links"`
	// Note says in one line why Penpot could not be read.
	Note string `json:"note,omitempty"`
}

// LinkedDesign is a link and what it points to.
type LinkedDesign struct {
	Link
	File           string      `json:"file,omitempty"`
	Revn           int         `json:"revn,omitempty"`
	Frame          *Frame      `json:"frame,omitempty"`
	Tokens         []Token     `json:"tokens,omitempty"`
	Components     []Component `json:"components,omitempty"`
	MoreTokens     int         `json:"more_tokens,omitempty"`
	MoreComponents int         `json:"more_components,omitempty"`
	// Note says in one line what is wrong with this link.
	Note string `json:"note,omitempty"`
}

// The limits of a LinkedDesign, and of one line of text from Penpot.
const (
	maxTokens     = 40
	maxComponents = 20
	maxLine       = 200
)

// Load reads the design each link points to. It returns nil, and does not call open, when there are no links.
// It never fails: what could not be read is said in a note.
func Load(ctx context.Context, links []Link, open func() (Caller, error)) *Context {
	if len(links) == 0 {
		return nil
	}
	out := &Context{Links: make([]LinkedDesign, len(links))}
	for i, l := range links {
		out.Links[i].Link = l
	}
	c, err := open()
	if err != nil {
		out.Note = unread(err)
		return out
	}
	type answer struct {
		file File
		err  error
	}
	files := map[string]answer{}
	for i := range out.Links {
		id := out.Links[i].FileID
		a, ok := files[id]
		if !ok {
			a.file, a.err = Read(ctx, c, id)
			files[id] = a
		}
		switch {
		case a.err == nil:
			out.Links[i].fill(a.file)
		case errors.As(a.err, new(*rpc.Error)): // Penpot answered: only this file is the problem
			out.Links[i].Note = OneLine(a.err.Error())
		default:
			out.Note = unread(a.err)
			return out
		}
	}
	return out
}

// Unavailable is the design of a ticket whose links could not be read.
func Unavailable(err error) *Context {
	return &Context{Links: []LinkedDesign{}, Note: "Penpot links not read: " + OneLine(err.Error())}
}

func unread(err error) string { return "Penpot design not read: " + OneLine(err.Error()) }

// fill adds the part of f that the link points to.
func (l *LinkedDesign) fill(f File) {
	l.File, l.Revn = f.Name, f.Revn
	tokens, components, err := f.Linked(l.Link)
	if err != nil {
		l.Note = OneLine(err.Error())
		return
	}
	if frame, ok := f.frame(l.FrameID); ok {
		frame.Tokens, frame.Components = nil, nil
		l.Frame = &frame
	}
	l.Tokens, l.MoreTokens = cut(tokens, maxTokens)
	components, l.MoreComponents = cut(components, maxComponents)
	for _, c := range components {
		c.Variants = nil
		l.Components = append(l.Components, c)
	}
}

// Linked are the tokens and components a link to f points to: those its board uses, or all of the file's for a
// link without a board. It fails when the board is not in the file any more.
func (f File) Linked(l Link) ([]Token, []Component, error) {
	if l.FrameID == "" {
		return f.Tokens, f.Components, nil
	}
	frame, ok := f.frame(l.FrameID)
	if !ok {
		return nil, nil, fmt.Errorf("board %s is not in %s any more", l.FrameID, f.Name)
	}
	tokens, components := f.used(frame)
	return tokens, components, nil
}

func cut[T any](items []T, limit int) ([]T, int) {
	if len(items) <= limit {
		return items, 0
	}
	return items[:limit], len(items) - limit
}

func (f File) frame(id string) (Frame, bool) {
	for _, b := range f.Frames {
		if b.ID == id {
			return b, true
		}
	}
	return Frame{}, false
}

// used are the tokens and components of a board. A token the file does not define has only its name.
func (f File) used(b Frame) (tokens []Token, components []Component) {
	for _, name := range b.Tokens {
		found := f.Definitions(name)
		if len(found) == 0 {
			found = []Token{{Name: name}}
		}
		tokens = append(tokens, found...)
	}
	for _, c := range f.Components {
		for _, id := range b.Components {
			if c.ID == id {
				components = append(components, c)
			}
		}
	}
	return tokens, components
}

// WriteText prints the design compactly; nothing for a nil Context.
func (c *Context) WriteText(w io.Writer) {
	if c == nil {
		return
	}
	fmt.Fprintf(w, "\nDesign:\n")
	for _, l := range c.Links {
		l.writeText(w)
	}
	if c.Note != "" {
		fmt.Fprintf(w, "  note: %s\n", c.Note)
	}
}

func (l LinkedDesign) writeText(w io.Writer) {
	title := ""
	if l.AC != "" {
		title = "[" + l.AC + "] "
	}
	switch {
	case l.Frame != nil:
		title += fmt.Sprintf("board %s (%gx%g, %s) of %s: ", OneLine(l.Frame.Name), l.Frame.Width, l.Frame.Height, OneLine(l.Frame.Page), OneLine(l.File))
	case l.File != "" && l.Note == "":
		title += "file " + OneLine(l.File) + ": "
	}
	fmt.Fprintf(w, "  - %s%s\n", title, l.URL)
	writeList(w, "tokens", l.Tokens, l.MoreTokens, Token.text)
	writeList(w, "components", l.Components, l.MoreComponents, Component.text)
	if l.Note != "" {
		fmt.Fprintf(w, "    note: %s\n", l.Note)
	}
}

func writeList[T any](w io.Writer, label string, items []T, more int, text func(T) string) {
	if len(items) == 0 {
		return
	}
	parts := make([]string, len(items))
	for i, item := range items {
		parts[i] = OneLine(text(item))
	}
	if more > 0 {
		parts = append(parts, fmt.Sprintf("and %d more", more))
	}
	fmt.Fprintf(w, "    %s: %s\n", label, strings.Join(parts, "; "))
}

func (t Token) text() string {
	if t.Type == "" && t.Value == "" {
		return t.Name + " (defined in a shared library)"
	}
	out := t.Name + " = " + t.Value
	if t.Resolved != "" {
		out += " -> " + t.Resolved
	}
	if t.Set != "" {
		return out + " (" + t.Type + ", " + t.Set + ")"
	}
	return out + " (" + t.Type + ")"
}

func (c Component) text() string {
	if len(c.Props) == 0 {
		return c.Name
	}
	parts := make([]string, len(c.Props))
	for i, p := range c.Props {
		parts[i] = p.Name + ": " + strings.Join(p.Values, "|")
	}
	return c.Name + " (" + strings.Join(parts, ", ") + ")"
}

// OneLine makes text written by someone else safe to print: one line, no control characters, not too long.
func OneLine(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(s); len(r) > maxLine {
		return string(r[:maxLine]) + "…"
	}
	return s
}

// NameKey makes the names of design and code comparable: color.on-primary, --color-on-primary and Color/OnPrimary are
// one, and so are IconButton, icon-button and "Icon Button". Two numbers stay apart: space.1-5 is not space.15.
// Different names can still share a key (on-primary and onprimary), so a caller has to expect more than one.
func NameKey(name string) string {
	var b strings.Builder
	var last rune
	apart := false
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			apart = true
			continue
		}
		if apart && unicode.IsDigit(last) && unicode.IsDigit(r) {
			b.WriteByte('-')
		}
		b.WriteRune(unicode.ToLower(r))
		last, apart = r, false
	}
	return b.String()
}
