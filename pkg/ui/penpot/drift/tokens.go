package drift

import (
	"fmt"
	"strings"

	"Dendrite/pkg/ui/penpot/design"
)

// tokens compares every linked token with the custom property of its name. When the code defines none of them it
// keeps its tokens elsewhere or under other names, which is a note and not a list of missing tokens.
func (c *comparison) tokens(wanted []*linked) {
	var missing, unclear []string
	compared := 0
	for _, in := range wanted {
		for _, name := range in.tokens {
			defs := in.file.Definitions(name)
			if len(defs) == 0 { // it comes from a shared library, which is not read
				continue
			}
			key, shown := "token "+name, designText(defs)
			coded := c.src.props[nameKey(name)]
			switch c.src.judge(defs, coded) {
			case same:
				c.add(key, shown, shown)
			case differs:
				c.add(key, shown, codeText(coded))
			case absent:
				missing = append(missing, key)
				c.design[key] = shown
				continue
			case unknown:
				unclear = append(unclear, design.OneLine(name))
			}
			compared++
		}
	}
	if len(missing) > 0 && compared == 0 {
		for _, key := range missing {
			delete(c.design, key)
		}
		c.rep.Notes = append(c.rep.Notes, "tokens not compared: the code defines none of the design's tokens as a CSS custom property (color.primary is --color-primary)")
	}
	if len(unclear) > 0 {
		c.rep.Notes = append(c.rep.Notes, "tokens whose values cannot be compared: "+strings.Join(unclear, ", "))
	}
}

type verdict int

const (
	same verdict = iota
	absent
	differs
	unknown
)

// judge says whether any definition in the design equals any definition in the code: a token has one for each
// theme on both sides. One pair that cannot be compared is enough to leave the token open.
func (c code) judge(defs []design.Token, coded []definition) verdict {
	out := absent
	for _, t := range defs {
		if !comparable(t.Type, tokenValue(t), "") {
			return unknown
		}
		for _, d := range coded {
			budget := maxExpansions
			for _, value := range c.expand(d.value, &budget) {
				switch compare(t.Type, tokenValue(t), value) {
				case same:
					return same
				case unknown:
					out = unknown
				default:
					out = max(out, differs)
				}
			}
		}
	}
	return out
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
