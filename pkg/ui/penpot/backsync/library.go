package backsync

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/rag"
)

// component is one exported UI component of the code.
type component struct {
	Name, Path string
	// Sign changes with every edit of the file, so an equal Sign means there is nothing to do.
	Sign string
	// Source is the file without the other components in it.
	Source string
}

// library are the components of the code by the key of their name. A name that several files define is left out.
type library struct {
	components map[string]component
	ambiguous  []string
	unclear    map[string]bool
}

// nameKey makes the names of code and design comparable: IconButton, icon-button and "Icon Button" are one.
func nameKey(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, name)
}

// componentFile is a file that may define components; tests and stories only use them.
var (
	componentFile = regexp.MustCompile(`\.(tsx|jsx|svelte)$`)
	usesOnly      = regexp.MustCompile(`\.(test|spec|stories)\.[a-z]+$`)
)

// readLibrary reads the components below dir as they are committed at HEAD.
func readLibrary(ctx context.Context, root, dir string) (*library, error) {
	files, err := componentFiles(ctx, root, dir)
	if err != nil {
		return nil, err
	}
	all, err := rag.NewRetriever().SymbolHashes(ctx, root)
	if err != nil {
		return nil, err
	}
	symbols := map[string][]rag.SymbolHash{}
	for _, h := range all {
		symbols[h.Path] = append(symbols[h.Path], h)
	}
	var found []component
	for _, path := range files {
		source, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			return nil, err
		}
		found = append(found, componentsIn(path, string(source), symbols[path])...)
	}
	return index(found), nil
}

// componentFiles lists the committed component files. The code of a merge is what counts, so a library with
// changes that are not committed is not read at all.
func componentFiles(ctx context.Context, root, dir string) ([]string, error) {
	specs := make([]string, 0, 3)
	for _, ext := range []string{"tsx", "jsx", "svelte"} {
		specs = append(specs, ":(glob)"+filepath.ToSlash(filepath.Join(dir, "**", "*."+ext)))
	}
	dirty, err := gitLines(ctx, root, append([]string{"status", "--porcelain", "-z", "--"}, specs...)...)
	if err != nil {
		return nil, err
	}
	if len(dirty) > 0 {
		return nil, errors.New("it has changes that are not committed")
	}
	files, err := gitLines(ctx, root, append([]string{"ls-files", "-z", "--"}, specs...)...)
	return slices.DeleteFunc(files, func(f string) bool { return !componentFile.MatchString(f) || usesOnly.MatchString(f) }), err
}

// gitLines runs git in root and splits its NUL-separated answer.
func gitLines(ctx context.Context, root string, args ...string) ([]string, error) {
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...).Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 }), nil
}

// componentsIn are the components a file exports: a Svelte file is one, named after the file; in a React file it
// is every exported function or class with a capital letter.
func componentsIn(path, source string, symbols []rag.SymbolHash) []component {
	if name, svelte := strings.CutSuffix(filepath.Base(path), ".svelte"); svelte {
		return []component{{Name: name, Path: path, Source: source, Sign: sign(path, source)}}
	}
	parts := []string{path}
	for _, s := range symbols {
		parts = append(parts, s.Symbol, s.Hash)
	}
	var out []component
	for _, s := range symbols {
		if isComponent(s) && exports(source, s.Symbol) {
			out = append(out, component{Name: s.Symbol, Path: path, Source: without(source, s, symbols), Sign: sign(parts...)})
		}
	}
	return out
}

func sign(parts ...string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(parts, "\x00"))))[:16]
}

func isComponent(s rag.SymbolHash) bool {
	return (s.Kind == "function" || s.Kind == "class") && s.Symbol != "" && unicode.IsUpper([]rune(s.Symbol)[0])
}

// exports says whether source exports name, at its definition or later.
func exports(source, name string) bool {
	return regexp.MustCompile(`(?m)^\s*export\s+(default\s+)?((async\s+)?function|const|let|var|class)\s+` + name + `\b` +
		`|^\s*export\s*\{[^}]*\b` + name + `\b` +
		`|^\s*export\s+default\s+` + name + `\b`).MatchString(source)
}

// without blanks the functions and classes beside c, because dendrite-core lists the props of a whole file.
func without(source string, c rag.SymbolHash, symbols []rag.SymbolHash) string {
	lines := strings.Split(source, "\n")
	for _, s := range symbols {
		beside := s.EndLine < c.StartLine || s.StartLine > c.EndLine
		if beside && (s.Kind == "function" || s.Kind == "class") {
			for i := max(s.StartLine, 1); i <= min(s.EndLine, len(lines)); i++ {
				lines[i-1] = ""
			}
		}
	}
	return strings.Join(lines, "\n")
}

func index(found []component) *library {
	lib := &library{components: map[string]component{}, unclear: map[string]bool{}}
	byKey := map[string][]component{}
	for _, c := range found {
		byKey[nameKey(c.Name)] = append(byKey[nameKey(c.Name)], c)
	}
	for _, key := range slices.Sorted(maps.Keys(byKey)) {
		same := byKey[key]
		if len(same) == 1 {
			lib.components[key] = same[0]
			continue
		}
		var paths []string
		for _, c := range same {
			paths = append(paths, c.Path)
		}
		lib.unclear[key] = true
		lib.ambiguous = append(lib.ambiguous, same[0].Name+" ("+strings.Join(paths, ", ")+")")
	}
	return lib
}

// since compares the library with what a design was last updated from: the keys of the components whose code
// changed, and of those the library does not list any more.
func (l *library) since(known map[string]shown) (changed, missing []string) {
	for key, c := range l.components {
		if known[key].Sign != c.Sign {
			changed = append(changed, key)
		}
	}
	for key := range known {
		if _, there := l.components[key]; !there && !l.unclear[key] {
			missing = append(missing, key)
		}
	}
	slices.Sort(changed)
	slices.Sort(missing)
	return changed, missing
}

// props reads the props of a component, sorted by name, without a ...rest collector.
func (l *library) props(ctx context.Context, c component) ([]coreclient.ComponentProp, error) {
	lang := "tsx" // it reads JSX too
	if filepath.Ext(c.Path) == ".svelte" {
		lang = "svelte"
	}
	props, err := coreclient.ComponentProps(ctx, lang, c.Source)
	if err != nil {
		return nil, fmt.Errorf("reading the props of %s: %w", c.Path, err)
	}
	props = slices.DeleteFunc(props, func(p coreclient.ComponentProp) bool { return p.Rest })
	slices.SortFunc(props, func(a, b coreclient.ComponentProp) int { return cmp.Compare(a.Name, b.Name) })
	return slices.CompactFunc(props, func(a, b coreclient.ComponentProp) bool { return a.Name == b.Name }), nil
}
