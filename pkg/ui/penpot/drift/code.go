package drift

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// definition is one value the code gives a custom property.
type definition struct{ value, file string }

// code is what the design is compared with.
type code struct {
	dir string
	// props are the CSS custom properties by nameKey.
	props map[string][]definition
	// files are the Svelte and React files by the nameKey of the component they are named after.
	files map[string][]string
	// unread are the style files that could not be read.
	unread []error
}

// nameKey makes names comparable across notations: color.on-primary, --color-on-primary and Color/OnPrimary are one.
func nameKey(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, name)
}

// sources are the files that hold custom properties or components.
var sources = []string{"*.css", "*.scss", "*.less", "*.svelte", "*.vue", "*.tsx", "*.jsx"}

// readCode reads the style and component files git knows in dir, ignored files left out.
func readCode(ctx context.Context, dir string) (code, error) {
	c := code{dir: dir, props: map[string][]definition{}, files: map[string][]string{}}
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
	c.files[nameKey(base)] = append(c.files[nameKey(base)], name)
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
		key := nameKey(m[1])
		c.props[key] = append(c.props[key], definition{value: strings.TrimSpace(m[2]), file: name})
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
	defs := c.props[nameKey(value[at[2]:at[3]])]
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
