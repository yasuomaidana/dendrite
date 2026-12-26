package drift

import (
	"errors"
	"slices"
	"strings"
	"unicode"

	"Dendrite/pkg/ui/penpot/design"
)

// names are the names of one side, as they are written, by their design.NameKey.
type names map[string][]string

func (n names) add(name string) {
	if key := design.NameKey(name); !slices.Contains(n[key], name) {
		n[key] = append(n[key], name)
	}
}

func namesOf(all []string) names {
	n := names{}
	for _, name := range all {
		n.add(name)
	}
	return n
}

// cssName is a name as a custom property is written: color.onPrimary is color-onPrimary.
func cssName(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return '-'
	}, name)
}

// spelled is a name in any style: Color/OnPrimary and color.on-primary are both color-on-primary. Several separators
// are one ("Brand / Colors" is brand-colors) and none counts at an end; the one before a digit stays, because it may be
// a minus: space.-1 is not space.1.
func spelled(name string) string {
	text := []rune(cssName(name))
	var out []rune
	for i, r := range text {
		minus := i+1 < len(text) && unicode.IsDigit(text[i+1])
		if r == '-' && !minus && (len(out) == 0 || out[len(out)-1] == '-') {
			continue
		}
		if i > 0 && unicode.IsUpper(r) && unicode.IsLower(text[i-1]) {
			out = append(out, '-')
		}
		out = append(out, unicode.ToLower(r))
	}
	return strings.TrimRight(string(out), "-")
}

// match is what the code may call a name of the design.
type match struct {
	names []string
	// unclear means that the names only look alike, and that there is more than one way to pair them.
	unclear bool
}

// find looks for the name of the design among those of the code. A name written the same in one of the styles, tried
// in order, is the one. Only without one do names count that are the same apart from separators and capitals, and
// of these only the ones that no other name of the design is written like.
func find(name string, designed, coded names, styles ...func(string) string) match {
	key := design.NameKey(name)
	for _, style := range styles {
		if same := like(coded[key], style, name); len(same) > 0 {
			return match{names: same}
		}
	}
	rest := unlike(coded[key], designed[key])
	rivals := unlike(designed[key], coded[key])
	return match{names: rest, unclear: len(rest) > 1 || len(rest) == 1 && slices.ContainsFunc(rivals, func(r string) bool { return spelled(r) != spelled(name) })}
}

// like are the names that are the same as name in a style.
func like(all []string, style func(string) string, name string) (out []string) {
	for _, n := range all {
		if style(n) == style(name) {
			out = append(out, n)
		}
	}
	return out
}

// unlike are the names that are spelled like none of the others.
func unlike(all, others []string) (out []string) {
	for _, n := range all {
		if len(like(others, spelled, n)) == 0 {
			out = append(out, n)
		}
	}
	return out
}

// unclearNames reports names that cannot be paired. Nothing is known about them, so the check is not complete.
func (c *comparison) unclearNames() {
	if len(c.unclear) > 0 {
		c.rep.unread("names that cannot be told apart: %s", errors.New(strings.Join(c.unclear, ", ")))
	}
}
