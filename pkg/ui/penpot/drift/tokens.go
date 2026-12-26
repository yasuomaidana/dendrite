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
	designed := names{}
	for _, in := range wanted {
		for _, t := range in.file.Tokens { // a token no link points to still claims its name in the code
			designed.add(t.Name)
		}
	}
	for _, in := range wanted {
		for _, name := range in.tokens {
			if defs := in.file.Definitions(name); len(defs) > 0 { // a shared library is not read
				v := c.token(name, defs, designed)
				found[v] = append(found[v], name)
			}
		}
	}
	c.tokenNotes(found)
}

// tokenNotes says which tokens were not compared, or not completely.
func (c *comparison) tokenNotes(found map[verdict][]string) {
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
func (c *comparison) token(name string, defs []design.Token, designed names) verdict {
	in := find(name, designed, c.src.propNames, cssName, spelled)
	var coded []definition
	for _, n := range in.names {
		coded = append(coded, c.src.props[n]...)
	}
	key, shown := "token "+name, designText(defs)
	v := in.settle(c.src.judge(defs, coded))
	switch v {
	case unpaired:
		c.unclear = append(c.unclear, fmt.Sprintf("%s (--%s)", name, strings.Join(in.names, ", --")))
	case same, partly:
		c.add(key, shown, shown)
	case differs:
		c.add(key, shown, codeText(coded, len(in.names) > 1))
	case absent:
		c.design[key] = shown
	}
	return v
}

// settle is the verdict on a token when its values were compared with those of every name it may have in the code. A
// value that none of them has is drift however the names belong together; one that some have proves nothing.
func (m match) settle(v verdict) verdict {
	if v == same && m.unclear || v == partly && len(m.names) > 1 {
		return unpaired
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
	unpaired // more than one name of the code may be the token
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

// codeText is what the code says and where, with the names of the properties when there are several.
func codeText(coded []definition, named bool) string {
	var parts []string
	for _, d := range coded {
		text := fmt.Sprintf("%s (%s)", d.value, d.file)
		if named {
			text = "--" + d.name + ": " + text
		}
		parts = append(parts, text)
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
