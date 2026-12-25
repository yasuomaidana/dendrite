package backsync

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"

	"Dendrite/pkg/coreclient"
)

// The block Dendrite owns in an annotation. Everything outside it belongs to the designer.
const (
	blockBegin = "[dendrite]"
	blockEnd   = "[/dendrite]"
	// maxAnnotation is what Penpot's editor lets a designer type (2.18).
	maxAnnotation = 300
)

// split takes the block out of an annotation and returns the designer's text and the block's.
func split(annotation string) (own, block string) {
	before, rest, found := strings.Cut(annotation, blockBegin)
	if !found {
		return annotation, ""
	}
	block, after, closed := strings.Cut(rest, blockEnd)
	if !closed { // someone cut the end off: what follows the marker cannot be told apart, so it stays
		return annotation, ""
	}
	return strings.TrimSpace(strings.TrimSpace(before) + "\n\n" + strings.TrimSpace(after)), strings.TrimSpace(block)
}

// join puts the block below the designer's text. It is false when both do not fit.
func join(own, block string) (string, bool) {
	text := strings.TrimSpace(own + "\n\n" + blockBegin + "\n" + block + "\n" + blockEnd)
	return text, len(utf16.Encode([]rune(text))) <= maxAnnotation
}

// describe is the longest text about the component that fits beside the designer's own. It is empty when none does.
func describe(own string, c component, props []coreclient.ComponentProp) string {
	status := "Implemented: " + c.Path
	texts := make([]string, len(props))
	for i, p := range props {
		texts[i] = propText(p)
	}
	for shown := len(texts); shown > 0; shown-- {
		line := strings.Join(texts[:shown], ", ")
		if left := len(texts) - shown; left > 0 {
			line += fmt.Sprintf(", and %d more", left)
		}
		if text := status + "\nProps: " + line; fits(own, text) {
			return text
		}
	}
	// A file without readable props may still have some, so nothing is said about them.
	if len(texts) > 0 {
		status += fmt.Sprintf("\nProps: %d", len(texts))
	}
	if fits(own, status) {
		return status
	}
	return ""
}

func fits(own, block string) bool {
	_, ok := join(own, block)
	return ok
}

// propText writes a prop as TypeScript does: size?: "sm"|"lg".
func propText(p coreclient.ComponentProp) string {
	text := p.Name
	if p.Optional {
		text += "?"
	}
	if t := canonicalType(p.Type); t != "" {
		text += ": " + t
	}
	return text
}

var (
	// typePart is a string, a comment, white space, a word or one other character of a type.
	typePart = regexp.MustCompile("(?s)\"(?:\\\\.|[^\"\\\\])*\"|'(?:\\\\.|[^'\\\\])*'|`(?:\\\\.|[^`\\\\])*`|/\\*.*?\\*/|//[^\n]*|\\s+|[\\w$]+|=>|.")
	wordEnd  = regexp.MustCompile(`[\w$]$`)
	word     = regexp.MustCompile(`^[\w$]`)
)

// opening is what a type may start after, so that a | or & there is only layout.
var opening = []string{"", "(", "<", "[", "{", ":", ",", ";", "=", "=>"}

// canonicalType writes a type the same way however the code is formatted: no comments, white space only between
// words, double quotes, no leading | and no separator before a closing bracket.
func canonicalType(t string) string {
	out := []string{""}
	for _, part := range typePart.FindAllString(t, -1) {
		if isLayout(part) {
			continue
		}
		last := out[len(out)-1]
		switch {
		case strings.Contains("|&", part) && slices.Contains(opening, last):
			continue
		case strings.Contains(")]}>", part) && (last == ";" || last == ","):
			out = out[:len(out)-1]
		case word.MatchString(part) && wordEnd.MatchString(last):
			part = " " + part
		}
		out = append(out, doubleQuoted(part))
	}
	return strings.Join(out, "")
}

func isLayout(part string) bool {
	return strings.TrimSpace(part) == "" || strings.HasPrefix(part, "//") || strings.HasPrefix(part, "/*")
}

func doubleQuoted(part string) string {
	if part[0] != '\'' || strings.Contains(part, `"`) || len(part) < 2 {
		return part
	}
	return `"` + strings.ReplaceAll(part[1:len(part)-1], `\'`, `'`) + `"`
}
