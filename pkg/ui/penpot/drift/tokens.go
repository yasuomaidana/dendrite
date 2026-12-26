package drift

import (
	"fmt"
	"slices"
	"strings"

	"Dendrite/pkg/ui/penpot/design"
)

// tokens compares every linked token with the custom property of its name. When the code defines none of them it
// keeps its tokens elsewhere or under other names, which is a note and not a list of missing tokens.
func (c *comparison) tokens(wanted []*linked) {
	found := map[verdict][]string{}
	for _, in := range wanted {
		for _, name := range in.tokens {
			if defs := in.file.Definitions(name); len(defs) > 0 { // a shared library is not read
				v := c.token(name, defs)
				found[v] = append(found[v], name)
			}
		}
	}
	if missing := found[absent]; len(missing) > 0 && len(found) == 1 {
		for _, name := range missing {
			delete(c.design, "token "+name)
		}
		c.rep.Notes = append(c.rep.Notes, "tokens not compared: the code defines none of the design's tokens as a CSS custom property (color.primary is --color-primary)")
	}
	if unclear := found[unknown]; len(unclear) > 0 {
		c.rep.Notes = append(c.rep.Notes, "tokens whose values cannot be compared: "+design.OneLine(strings.Join(unclear, ", ")))
	}
	if some := found[partly]; len(some) > 0 {
		c.rep.Notes = append(c.rep.Notes, "tokens that agree in one definition and not in all (themes are not told apart): "+design.OneLine(strings.Join(some, ", ")))
	}
}

// token compares one token and records the pair, unless its values cannot be compared.
func (c *comparison) token(name string, defs []design.Token) verdict {
	key, shown, coded := "token "+name, designText(defs), c.src.props[design.NameKey(name)]
	v := c.src.judge(defs, coded)
	switch v {
	case same, partly:
		c.add(key, shown, shown)
	case differs:
		c.add(key, shown, codeText(coded))
	case absent:
		c.design[key] = shown
	}
	return v
}

type verdict int

const (
	same   verdict = iota
	partly         // some definitions agree and others do not, or cannot be compared
	absent
	differs
	unknown
)

// judge compares every definition in the design with every one in the code: a token has one for each theme on both
// sides, and nothing says which belong together. So one pair that agrees is no drift, and a definition without a
// partner is only told. A design value that cannot be compared leaves the token open.
func (c code) judge(defs []design.Token, coded []definition) verdict {
	var values []string
	for _, d := range coded {
		budget := maxExpansions
		values = append(values, c.expand(d.value, &budget)...)
	}
	out := absent
	partnered := map[string]bool{} // the values of the code that a definition in the design equals
	alone := false                 // a definition in the design equals none in the code
	for _, t := range defs {
		if !comparable(t.Type, tokenValue(t), "") {
			return unknown
		}
		found := false
		for _, value := range values {
			v := compare(t.Type, tokenValue(t), value)
			if v == same {
				found, partnered[value] = true, true
			} else {
				out = max(out, v)
			}
		}
		alone = alone || !found
	}
	switch {
	case len(partnered) == 0:
		return out
	case alone || slices.ContainsFunc(values, func(v string) bool { return !partnered[v] }):
		return partly
	}
	return same
}

func tokenValue(t design.Token) string {
	if t.Resolved != "" {
		return t.Resolved
	}
	return t.Value
}

// designText is what the design says: the value as written and, for an alias, what it stands for.
func designText(defs []design.Token) string {
	var parts []string
	for _, t := range defs {
		text := t.Value
		if t.Resolved != "" {
			text += " -> " + t.Resolved
		}
		parts = append(parts, text)
	}
	return joinUnique(parts)
}

// codeText is what the code says and where.
func codeText(coded []definition) string {
	var parts []string
	for _, d := range coded {
		parts = append(parts, fmt.Sprintf("%s (%s)", d.value, d.file))
	}
	return joinUnique(parts)
}

func joinUnique(parts []string) string {
	var out []string
	seen := map[string]bool{}
	for _, p := range parts {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return strings.Join(out, " | ")
}
