package bind

import (
	"path"
	"strings"
	"unicode"

	"Dendrite/pkg/testintel/decompose"
)

// Suggestion is the helper to write for a CREATE_NEW step.
type Suggestion struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// helperKind is where a new helper goes for a language and target kind ("" matches any target kind); {name}
// in the path template is the helper's name.
type helperKind struct {
	lang, target, kind, path string
}

var helperKinds = []helperKind{
	{lang: "rust", kind: "rstest fixture", path: "tests/common/mod.rs"},
	{lang: "go", kind: "Go t.Helper() function", path: "internal/testkit/testkit.go"},
	{lang: "ts", target: "ui", kind: "Playwright page object method", path: "e2e/pages/{name}.ts"},
	{lang: "ts", kind: "Vitest helper", path: "tests/helpers/{name}.ts"},
}

// suggestFor proposes a helper for a CREATE_NEW binding: the kind from the language and the step's target, a
// name from its action and target, and the directory of the closest candidate (or the language's helper dir).
func suggestFor(b Binding, s decompose.Step, lang string) *Suggestion {
	if b.Decision != CreateNew {
		return nil
	}
	lang = normalizeLang(lang)
	h := helperKinds[len(helperKinds)-1]
	for _, k := range helperKinds {
		if k.lang == lang && (k.target == "" || k.target == s.Target.Kind) {
			h = k
			break
		}
	}
	words := strings.Fields(s.Action + " " + s.Target.Name)
	name := camel(words)
	if lang == "rust" {
		name = snake(words)
	}
	file := strings.ReplaceAll(h.path, "{name}", name)
	if len(b.Candidates) > 0 {
		file = path.Join(path.Dir(b.Candidates[0].File), path.Base(file))
	}
	return &Suggestion{Kind: h.kind, Name: name, Path: file}
}

func normalizeLang(lang string) string {
	switch strings.ToLower(lang) {
	case "rust", "rs":
		return "rust"
	case "go", "golang":
		return "go"
	}
	return "ts"
}

// camel joins words as an identifier: "open the login page" is openTheLoginPage.
func camel(words []string) string {
	var b strings.Builder
	for _, w := range words {
		w = keepIdent(w)
		if w == "" {
			continue
		}
		if b.Len() == 0 {
			b.WriteString(strings.ToLower(w))
			continue
		}
		r := []rune(strings.ToLower(w))
		r[0] = unicode.ToUpper(r[0])
		b.WriteString(string(r))
	}
	return b.String()
}

// snake joins words with underscores: open_the_login_page.
func snake(words []string) string {
	var parts []string
	for _, w := range words {
		if w = strings.ToLower(keepIdent(w)); w != "" {
			parts = append(parts, w)
		}
	}
	return strings.Join(parts, "_")
}

func keepIdent(w string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, w)
}
