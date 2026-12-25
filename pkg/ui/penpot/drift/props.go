package drift

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"Dendrite/pkg/ui/penpot"
	"Dendrite/pkg/ui/penpot/design"
)

// resting are the names designers give the look of a component in no particular state.
var resting = []string{"default", "rest", "normal", "enabled", "idle", "none"}

// components compares the variant properties of every linked component with the props of the file named after it.
// The code may have more props: a design shows only what changes the look.
func (c *comparison) components(wanted []*linked) {
	var without []string
	for _, in := range wanted {
		for _, comp := range in.components {
			if len(comp.Props) == 0 {
				continue
			}
			name := comp.Name[strings.LastIndex(comp.Name, "/")+1:]
			files := c.src.files[nameKey(name)]
			if len(files) == 0 {
				without = append(without, design.OneLine(comp.Name))
				continue
			}
			c.component(comp, files)
		}
	}
	if len(without) > 0 {
		c.rep.Notes = append(c.rep.Notes, "components without a Svelte or React file of that name: "+strings.Join(without, ", "))
	}
}

// component compares one component with the props and states of all files that carry its name.
func (c *comparison) component(comp design.Component, files []string) {
	var props, states []string
	for _, f := range files {
		spec, err := penpot.NewParser().ParseFile(filepath.Join(c.src.dir, f))
		if err != nil {
			c.rep.unread("%s", err)
			return
		}
		props, states = append(props, spec.Props...), append(states, spec.States...)
	}
	has := "none"
	if len(props) > 0 {
		has = strings.Join(props, ", ")
	}
	for _, p := range comp.Props {
		key, shown := fmt.Sprintf("prop %s.%s", comp.Name, p.Name), strings.Join(p.Values, "|")
		if hasName(props, p.Name) || drawsStates(p.Values, states) {
			c.add(key, shown, shown)
		} else {
			c.add(key, shown, fmt.Sprintf("no such prop: it has %s (%s)", has, strings.Join(files, ", ")))
		}
	}
}

func hasName(names []string, want string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return nameKey(n) == nameKey(want) })
}

// drawsStates says whether a variant property only draws states the markup styles (hover:, focus:), which are no props.
func drawsStates(values, states []string) bool {
	return !slices.ContainsFunc(values, func(v string) bool { return !hasName(resting, v) && !hasName(states, v) })
}
