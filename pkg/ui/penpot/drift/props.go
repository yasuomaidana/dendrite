package drift

import (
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
	for _, in := range wanted {
		for _, comp := range in.components {
			if len(comp.Props) == 0 {
				continue
			}
			in := find(baseName(comp), designed, c.src.fileNames, spelled)
			if len(in.names) == 0 {
				without = append(without, design.OneLine(comp.Name))
				continue
			}
			var files []string
			for _, n := range in.names {
				files = append(files, c.src.files[n]...)
			}
			if in.unclear {
				c.collides(comp.Name, files)
			}
			hidden = append(hidden, c.component(comp, files)...)
		}
	}
	if len(without) > 0 {
		c.rep.Notes = append(c.rep.Notes, "components without a Svelte or React file of that name: "+strings.Join(without, ", "))
	}
	if len(hidden) > 0 {
		c.rep.unread("props that may exist where the file does not show them (an imported type, ...rest, forwardRef, a state in a style sheet): %s", errors.New(strings.Join(hidden, ", ")))
	}
}

// baseName is the name of a component without its path.
func baseName(c design.Component) string { return c.Name[strings.LastIndex(c.Name, "/")+1:] }

// component compares one component with the props and states of all files that carry its name. It returns the
// properties that are missing there without proof that the code has none.
func (c *comparison) component(comp design.Component, files []string) (hidden []string) {
	var props, drawn []string
	open := false
	for _, f := range files {
		spec, err := penpot.NewParser().ParseFile(filepath.Join(c.src.dir, f))
		if err != nil {
			c.rep.unread("%s", err)
			return nil
		}
		props, drawn, open = append(props, spec.Props...), append(drawn, spec.States...), open || spec.OpenProps
	}
	has := "none"
	if len(props) > 0 {
		has = strings.Join(props, ", ")
	}
	designed, coded := names{}, namesOf(props)
	for _, p := range comp.Props {
		designed.add(p.Name)
	}
	drawn = slices.Concat(resting, drawn, props) // a state can be a prop of its own: disabled
	for _, p := range comp.Props {
		key, shown := fmt.Sprintf("prop %s.%s", comp.Name, p.Name), strings.Join(p.Values, "|")
		in := find(p.Name, designed, coded, spelled)
		if in.unclear {
			c.collides(comp.Name+"."+p.Name, in.names)
		}
		switch {
		case len(in.names) > 0 || allIn(p.Values, drawn):
			c.add(key, shown, shown)
		case open || allIn(p.Values, slices.Concat(drawn, interaction)):
			hidden = append(hidden, fmt.Sprintf("%s.%s (%s)", comp.Name, p.Name, strings.Join(files, ", ")))
		default:
			c.add(key, shown, fmt.Sprintf("no such prop: it has %s (%s)", has, strings.Join(files, ", ")))
		}
	}
	return hidden
}

func hasName(names []string, want string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return design.NameKey(n) == design.NameKey(want) })
}

func allIn(values, names []string) bool {
	return !slices.ContainsFunc(values, func(v string) bool { return !hasName(names, v) })
}
