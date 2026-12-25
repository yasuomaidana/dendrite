package backsync

import (
	"Dendrite/pkg/ui/penpot/design"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	// codeFile is a file that may export a component, in the library or beside it.
	codeFile = regexp.MustCompile(`\.([cm]?[jt]s|[jt]sx|svelte)$`)
	// defaultExport is what a file exports by default, up to the end of the statement.
	defaultExport = regexp.MustCompile(`(?m)^\s*export\s+default\s+([^;]*)`)
	// definition is a default export that says its own name.
	definition = regexp.MustCompile(`^((async|abstract)\s+)*(function|class)\b`)
)

// reallyGone keeps the components whose name no file exports any more. dendrite-rag lists no component for one
// that is wrapped in memo() or forwardRef(), so a component missing from the library alone proves nothing: when
// the code still has the name, the design keeps its block and the report says why.
func (s *syncer) reallyGone(missing []string, known map[string]shown) ([]string, error) {
	var gone []string
	for _, key := range missing {
		name := known[key].Name
		path, err := stillExported(s.ctx, s.opts.Root, name)
		if err != nil {
			return nil, err
		}
		if path == "" {
			gone = append(gone, key)
			continue
		}
		s.rep.note("%s is still in the code (%s), but cannot be read as a component of the library: its block stays and may be out of date", name, path)
	}
	return gone, nil
}

// stillExported is a committed file anywhere in the repository that seems to export name, or empty. It reads text
// and not syntax, so it rather finds a name too much: that costs a note, a name too few a false statement.
func stillExported(ctx context.Context, root, name string) (string, error) {
	files, err := gitLines(ctx, root, "ls-files", "-z")
	if err != nil {
		return "", err
	}
	named := exportOf(name)
	for _, path := range files {
		if !codeFile.MatchString(path) || usesOnly.MatchString(path) {
			continue
		}
		source, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			return "", err
		}
		if named.Match(source) || exportsByDefault(path, string(source), name) {
			return path, nil
		}
	}
	return "", nil
}

// exportOf matches an export that says name: a definition, a list, a destructured value or CommonJS.
func exportOf(name string) *regexp.Regexp {
	n := `\b` + regexp.QuoteMeta(name) + `\b`
	return regexp.MustCompile(`(?m)^\s*export\s+((default|declare|abstract|async)\s+)*(function|const|let|var|class)\s+` + n +
		`|^\s*export\s+((const|let|var)\s*)?\{[^}]*` + n +
		`|^\s*export\s*\*\s*as\s+` + n +
		`|\bexports\b[^;]*` + n)
}

// exportsByDefault says whether the default export of a file may be the component: it is made from it, or it has
// no name of its own and the file has the component's.
func exportsByDefault(path, source, name string) bool {
	stem := fileKey(path)
	if strings.HasSuffix(path, ".svelte") {
		return stem == design.NameKey(name)
	}
	uses := regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`)
	return slices.ContainsFunc(defaultExport.FindAllStringSubmatch(source, -1), func(m []string) bool {
		return !definition.MatchString(m[1]) && (stem == design.NameKey(name) || uses.MatchString(m[1]))
	})
}

// fileKey is the key of the name a file gives its default export: ui/Button.tsx and ui/button/index.tsx are both button.
func fileKey(path string) string {
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if stem == "index" {
		stem = filepath.Base(filepath.Dir(path))
	}
	return design.NameKey(stem)
}
