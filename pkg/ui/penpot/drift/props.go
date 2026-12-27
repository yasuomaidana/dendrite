package drift

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"Dendrite/pkg/ui/penpot"
	"Dendrite/pkg/ui/penpot/design"
)

// resting are the names designers give the look of a component in no particular state.
var resting = []string{"default", "rest", "normal", "enabled", "idle", "none"}

// interaction are the states a style sheet can draw without the component knowing.
var interaction = []string{"hover", "focus", "focused", "focus-visible", "active", "pressed", "disabled"}

// components compares the variant properties of every linked component with the props of the file named after it.
// The code may have more props: a design shows only what changes the look.
func (c *comparison) components(wanted []*linked) {
	var without, hidden []string
	designed := names{}
	for _, in := range wanted {
		for _, comp := range in.file.Components {
			designed.add(baseName(comp))
		}
	}
	for _, comp := range withProps(wanted) {
		in := find(baseName(comp), designed, c.src.fileNames, spelled)
		if len(in.names) == 0 {
			without = append(without, design.OneLine(comp.Name))
			continue
		}
		hidden = append(hidden, c.component(comp, in)...)
	}
	if len(without) > 0 {
		c.rep.Notes = append(c.rep.Notes, "components without a Svelte or React file of that name: "+strings.Join(without, ", "))
	}
	if len(hidden) > 0 {
		c.rep.unread("props that may exist where the file does not show them (an imported type, ...rest, forwardRef, a state in a style sheet): %s", errors.New(strings.Join(hidden, ", ")))
	}
}

// withProps are the linked components that have variant properties.
func withProps(wanted []*linked) (out []design.Component) {
	for _, in := range wanted {
		for _, comp := range in.components {
			if len(comp.Props) > 0 {
				out = append(out, comp)
			}
		}
	}
	return out
}

// baseName is the name of a component without its path.
func baseName(c design.Component) string { return c.Name[strings.LastIndex(c.Name, "/")+1:] }

// surface is what the files of a component show of it.
type surface struct {
	files, props, drawn []string
	// open means that there may be props the files do not show.
	open bool
}

// surface reads the files that may be the component.
func (c *comparison) surface(in match) (out surface, err error) {
	for _, n := range in.names {
		out.files = append(out.files, c.src.files[n]...)
	}
	for _, f := range out.files {
		spec, err := penpot.NewParser().ParseFile(filepath.Join(c.src.dir, f))
		if err != nil {
			return out, err
		}
		out.props, out.drawn, out.open = append(out.props, spec.Props...), append(out.drawn, spec.States...), out.open || spec.OpenProps
	}
	return out, nil
}

// component compares one component with the props and states of all files that carry its name. It returns the
// properties that are missing there without proof that the code has none.
func (c *comparison) component(comp design.Component, in match) (hidden []string) {
	has, err := c.surface(in)
	if err != nil {
		c.rep.unread("%s", err)
		return nil
	}
	files := strings.Join(has.files, ", ")
	if in.unclear {
		c.unclear = append(c.unclear, fmt.Sprintf("%s (%s)", comp.Name, files))
	}
	designed := names{}
	for _, p := range comp.Props {
		designed.add(p.Name)
	}
	for _, p := range comp.Props {
		name, shown := comp.Name+"."+p.Name, strings.Join(p.Values, "|")
		key, prop := "prop "+name, find(p.Name, designed, namesOf(has.props), spelled)
		switch v := has.judge(p, prop); {
		case prop.unclear:
			c.unclear = append(c.unclear, fmt.Sprintf("%s (%s)", name, strings.Join(prop.names, ", ")))
		case v == unknown:
			hidden = append(hidden, fmt.Sprintf("%s (%s)", name, files))
		case v == absent:
			c.add(key, shown, fmt.Sprintf("no such prop: it has %s (%s)", cmp.Or(strings.Join(has.props, ", "), "none"), files))
		case !in.unclear: // else the prop may be another component's
			c.add(key, shown, shown)
		}
	}
	return hidden
}

// judge says whether the files show a property of the design: as a prop, or because it only names states.
func (s surface) judge(p design.Prop, prop match) verdict {
	drawn := slices.Concat(resting, s.drawn, s.props) // a state can be a prop of its own: disabled
	switch {
	case len(prop.names) > 0 || allIn(p.Values, drawn):
		return same
	case s.open || allIn(p.Values, slices.Concat(drawn, interaction)):
		return unknown
	}
	return absent
}

func hasName(names []string, want string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return design.NameKey(n) == design.NameKey(want) })
}

func allIn(values, names []string) bool {
	return !slices.ContainsFunc(values, func(v string) bool { return !hasName(names, v) })
}
