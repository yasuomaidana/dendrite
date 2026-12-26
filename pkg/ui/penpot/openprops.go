package penpot

import (
	"regexp"
	"strings"
)

// dendrite-core lists the props it can read and does not say when there are others. Until it does, these expressions
// find the forms it does not read. They only ever make a list "open"; no prop is taken from them.
var (
	// hidden are forms whose props are declared elsewhere, by language.
	hidden = map[string]*regexp.Regexp{
		"svelte": regexp.MustCompile(`\$\$(?:props|restProps)\b|\bexport\s*\{`),
		// A re-export, a class, and a default export that is a call or has no name.
		"tsx": regexp.MustCompile(`\bexport\s*(?:\*|\{[^}]*\}\s*from\b)|\bclass\s+[A-Z]\w*[^{]*\bextends\b|\bexport\s+default\s+[\w$.]*\s*(?:<[^()]*>)?\(`),
	}
	// whole finds a component that takes its props as one variable, and the type of it: (props: ButtonProps). A
	// component made by a call, such as forwardRef(...), matches as a variable without a type.
	whole = map[string]*regexp.Regexp{
		"svelte": regexp.MustCompile(`\b(?:let|const)\s+[\w$]+\s*(?::([^=;]+))?=\s*\$props\(`),
		"tsx":    regexp.MustCompile(`\b(?:function\s+[A-Z]\w*\s*(?:<[^()]*>)?\s*\(|(?:const|let|var)\s+[A-Z]\w*\s*(?::[^\n;]*?)?=\s*(?:<[^()]*>)?\s*\(?)\s*[A-Za-z_$][\w$]*\s*(?::([^,)=]+))?`),
	}
	typeName = regexp.MustCompile(`^\s*[A-Za-z_$][\w$]*\s*$`)
	// complete finds the types that are written out in the file: neither extended nor joined with another.
	complete = regexp.MustCompile(`\b(?:interface\s+([\w$]+)\s*\{|type\s+([\w$]+)\s*=\s*\{[^{}]*\}\s*(?:[;\n]|$))`)
)

// hidesProps says whether a component in source may take props that dendrite-core does not list.
func hidesProps(lang, source string) bool {
	if hidden[lang].MatchString(source) {
		return true
	}
	known := map[string]bool{}
	for _, m := range complete.FindAllStringSubmatch(source, -1) {
		known[m[1]+m[2]] = true
	}
	for _, m := range whole[lang].FindAllStringSubmatch(source, -1) {
		if !typeName.MatchString(m[1]) || !known[strings.TrimSpace(m[1])] {
			return true
		}
	}
	return false
}
