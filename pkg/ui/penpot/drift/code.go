package drift

import (
	"Dendrite/pkg/ui/penpot/design"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// definition is one value the code gives a custom property.
type definition struct{ name, value, file string }

// code is what the design is compared with.
type code struct {
	dir string
	// props are the CSS custom properties by name, without the --.
	props     map[string][]definition
	propNames names
	// files are the Svelte and React files by the component they are named after.
	files     map[string][]string
	fileNames names
	// unread are the style files that could not be read.
	unread []error
}

// sources are the files that hold custom properties or components.
var sources = []string{"*.css", "*.scss", "*.less", "*.svelte", "*.vue", "*.tsx", "*.jsx"}

// readCode reads the style and component files git knows in dir, ignored files left out.
func readCode(ctx context.Context, dir string) (code, error) {
	c := code{dir: dir, props: map[string][]definition{}, propNames: names{}, files: map[string][]string{}, fileNames: names{}}
	args := append([]string{"-C", dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--"}, sources...)
	out, err := exec.CommandContext(ctx, "git", args...).Output()
	if err != nil {
		return c, fmt.Errorf("listing the files of %s: %w", dir, err)
	}
	for _, name := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		switch filepath.Ext(name) {
		case ".tsx", ".jsx":
			c.addComponent(name)
		case ".svelte":
			c.addComponent(name)
			c.addStyles(name)
		case ".css", ".scss", ".less", ".vue":
			c.addStyles(name)
		}
	}
	return c, nil
}

// addComponent files a component under its name: Button.svelte, icon-button.tsx or Button/index.tsx.
func (c *code) addComponent(name string) {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	if base == "index" {
		base = filepath.Base(filepath.Dir(name))
	}
	c.fileNames.add(base)
	c.files[base] = append(c.files[base], name)
}

var (
	cssComment = regexp.MustCompile(`(?s)/\*.*?\*/|(?m)^\s*//.*$`)
	// property needs the ; or } that ends a declaration, so the selector .a--b:hover { is not one.
	// A value may hold a Sass or Less interpolation: #{$primary}, @{primary}.
	property = regexp.MustCompile(`(?:^|[\s;{])--([\w-]+)\s*:\s*((?:[#@]\{[^{}]*\}|[^;{}])+)[;}]`)
	varRef   = regexp.MustCompile(`var\(\s*--([\w-]+)\s*(?:,([^()]*))?\)`)
)

func (c *code) addStyles(name string) {
	data, err := os.ReadFile(filepath.Join(c.dir, name))
	if errors.Is(err, fs.ErrNotExist) { // deleted in the working copy, not yet in git
		return
	}
	if err != nil {
		c.unread = append(c.unread, err)
		return
	}
	// One ; cannot both end a match and start the next, so each declaration gets a line of its own.
	text := strings.ReplaceAll(cssComment.ReplaceAllString(string(data), ""), ";", ";\n")
	for _, m := range property.FindAllStringSubmatch(text, -1) {
		c.propNames.add(m[1])
		c.props[m[1]] = append(c.props[m[1]], definition{name: m[1], value: strings.TrimSpace(m[2]), file: name})
	}
}

// maxExpansions bounds the values one property is expanded to: every theme multiplies them, and a loop has no end.
const maxExpansions = 64

// expand replaces the var() references in value: one result for each combination of definitions. A reference to an
// unknown property without a fallback stays.
func (c code) expand(value string, budget *int) []string {
	at := varRef.FindStringSubmatchIndex(value)
	if at == nil || *budget <= 0 {
		return []string{value}
	}
	defs := c.props[value[at[2]:at[3]]] // CSS knows only the exact name
	if len(defs) == 0 && at[4] >= 0 {
		defs = []definition{{value: value[at[4]:at[5]]}}
	}
	if len(defs) == 0 {
		return []string{value}
	}
	var out []string
	for _, d := range defs {
		*budget--
		out = append(out, c.expand(value[:at[0]]+d.value+value[at[1]:], budget)...)
	}
	return out
}

// dangling are the var() references in the values of a property that name no property of the code and have no
// fallback, each once, with the name the code has that looks like it.
func (c code) dangling(coded []definition) (out []string) {
	for _, d := range coded {
		budget := maxExpansions
		for _, value := range c.expand(d.value, &budget) {
			for _, ref := range c.unknownRefs(value) {
				text := fmt.Sprintf("var(--%s) in %s", ref, d.file)
				if like := c.propNames[design.NameKey(ref)]; len(like) > 0 {
					text += "; the code has --" + strings.Join(like, ", --")
				}
				if !slices.Contains(out, text) {
					out = append(out, text)
				}
			}
		}
	}
	return out
}

// unknownRefs are the properties a value refers to that the code does not define, fallbacks left out.
func (c code) unknownRefs(value string) (out []string) {
	for _, at := range varRef.FindAllStringSubmatchIndex(value, -1) {
		if name := value[at[2]:at[3]]; len(c.props[name]) == 0 && at[4] < 0 {
			out = append(out, name)
		}
	}
	return out
}
