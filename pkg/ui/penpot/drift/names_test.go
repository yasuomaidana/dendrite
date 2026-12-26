package drift

import (
	"strings"
	"testing"

	"Dendrite/pkg/testkit"
)

func spacing(name, value string) string { return dtcg(name, "spacing", value) }

// lines are the differences and notes of a report, one a line.
func lines(rep *Report) string {
	var out []string
	for _, d := range rep.Differences {
		out = append(out, d.String())
	}
	return strings.Join(append(out, rep.Notes...), "\n")
}

const swapped = "token space.1-5: design 6, code 60px (a.css)\ntoken space.15: design 60, code 6px (a.css)"

func TestNamesThatOnlyLookAlikeAreComparedSeparately(t *testing.T) {
	steps := spacing("space.1-5", "6") + "," + spacing("space.15", "60")
	primary := spacing("color.on-primary", "1") + "," + spacing("color.onprimary", "2")
	for name, c := range map[string]struct{ tokens, css, want string }{
		"both right":                     {steps, "--space-1-5: 6px; --space-15: 60px", ""},
		"both wrong":                     {steps, "--space-1-5: 60px; --space-15: 6px", swapped},
		"one missing":                    {steps, "--space-1-5: 6px", "token space.15: design 60, code not defined"},
		"the other missing":              {steps, "--space-15: 60px", "token space.1-5: design 6, code not defined"},
		"a dot for the dash":             {spacing("space.1.5", "6") + "," + spacing("space.15", "60"), "--space-1-5: 6px; --space-15: 60px", ""},
		"a negative step":                {spacing("space.-1", "-4") + "," + spacing("space.1", "4"), "--space--1: 4px; --space-1: -4px", "token space.-1: design -4, code 4px (a.css)\ntoken space.1: design 4, code -4px (a.css)"},
		"words, both right":              {primary, "--color-on-primary: 1; --color-onprimary: 2", ""},
		"words, both wrong":              {primary, "--color-on-primary: 2; --color-onprimary: 1", "token color.on-primary: design 1, code 2 (a.css)\ntoken color.onprimary: design 2, code 1 (a.css)"},
		"words, one missing":             {primary, "--color-on-primary: 1", "token color.onprimary: design 2, code not defined"},
		"capitals, both wrong":           {spacing("onPrimary", "1") + "," + spacing("on-primary", "2"), "--onPrimary: 2; --on-primary: 1", "token on-primary: design 2, code 1 (a.css)\ntoken onPrimary: design 1, code 2 (a.css)"},
		"var() means exactly one":        {spacing("t", "60"), "--space-1-5: 6px; --space-15: 60px; --t: var(--space-15)", ""},
		"var() with a name not there":    {spacing("t", "6"), "--space-1-5: 6px; --t: var(--space-15, 7px)", "token t: design 6, code var(--space-15, 7px) (a.css)"},
		"two styles of one name":         {spacing("Color/OnPrimary", "1") + "," + spacing("color.on-primary", "1"), "--color-on-primary: 1", ""},
		"an alias in the code, no doubt": {spacing("Color/OnPrimary", "1"), "--color-on-primary: 1; --color-onPrimary: var(--color-on-primary)", ""},
		"unlike every one it may be":     {spacing("coloronprimary", "3"), "--color-on-primary: 1; --color-onprimary: 2", "token coloronprimary: design 3, code --color-on-primary: 1 (a.css) | --color-onprimary: 2 (a.css)"},
	} {
		t.Run(name, func(t *testing.T) {
			rep := check(t, map[string]string{"a.css": ":root { " + c.css + "; }"}, designFile(c.tokens))
			testkit.Equal(t, "report", lines(rep), c.want)
			testkit.Equal(t, "incomplete", rep.Incomplete, false)
		})
	}
}

func TestNamesThatStillCollideAreReportedAndNotChosen(t *testing.T) {
	for name, c := range map[string]struct{ tokens, css, want string }{
		"two in the code":   {spacing("coloronprimary", "1"), "--color-on-primary: 1; --color-onprimary: 2", "coloronprimary (--color-on-primary, --color-onprimary)"},
		"two styles":        {spacing("Color/OnPrimary", "1"), "--color-on-primary: 1; --color-onPrimary: 2", "Color/OnPrimary (--color-on-primary, --color-onPrimary)"},
		"two in the design": {spacing("color.on-primary", "1") + "," + spacing("color.onprimary", "1"), "--coloronprimary: 1", "color.on-primary (--coloronprimary), color.onprimary (--coloronprimary)"},
	} {
		t.Run(name, func(t *testing.T) {
			rep := check(t, map[string]string{"a.css": ":root { " + c.css + "; }"}, designFile(c.tokens))
			incomplete(t, rep, "names that cannot be told apart: "+c.want)
		})
	}
}

func TestComponentsAndPropsThatCollideAreReported(t *testing.T) {
	const tone = `export const X = ({ tone }) => <b>{tone}</b>;`
	const size = `export const X = ({ size }) => <b>{size}</b>;`
	for name, c := range map[string]struct {
		files map[string]string
		body  string
		want  string
	}{
		"digits": {map[string]string{"Grid-1-5.tsx": tone, "Grid15.tsx": size}, designFile("", variant("1", "Grid 1.5", "tone", "x"), variant("2", "Grid 15", "tone", "x")),
			"prop Grid 15.tone: design x, code no such prop: it has size (Grid15.tsx)"},
		"the file spelled like it counts": {map[string]string{"icon-button.tsx": size, "Iconbutton.tsx": tone}, designFile("", variant("1", "IconButton", "tone", "x")),
			"prop IconButton.tone: design x, code no such prop: it has size (icon-button.tsx)"},
		"styles of one name are one": {map[string]string{"icon-button.tsx": size, "IconButton.tsx": tone}, designFile("", variant("1", "Icon Button", "tone", "x")), ""},
		"files": {map[string]string{"icon-button.tsx": size, "Iconbutton.tsx": tone}, designFile("", variant("1", "ICONBUTTON2", "tone", "x"), variant("2", "iconButTon", "tone", "x")),
			"components without a Svelte or React file of that name: ICONBUTTON2\nnames that cannot be told apart: iconButTon (Iconbutton.tsx, icon-button.tsx)"},
		"props": {map[string]string{"Tag.tsx": `export const Tag = ({ iconLeft }) => <b>{iconLeft}</b>;`}, designFile("", variant("1", "Tag", "Icon Left", "x"), variant("2", "Tag", "iconleft", "x")),
			"prop Tag.iconleft: design x, code no such prop: it has iconLeft (Tag.tsx)"},
		"props that may both be it": {map[string]string{"Tag.tsx": `export const Tag = ({ iconleft }) => <b>{iconleft}</b>;`}, designFile("", variant("1", "Tag", "Icon Left", "x"), variant("2", "Tag", "iconLe-ft", "x")),
			"names that cannot be told apart: Tag.Icon Left (iconleft), Tag.iconLe-ft (iconleft)"},
	} {
		t.Run(name, func(t *testing.T) {
			rep := check(t, c.files, c.body)
			testkit.Equal(t, "report", lines(rep), c.want)
			testkit.Equal(t, "incomplete", rep.Incomplete, strings.Contains(c.want, "told apart"))
		})
	}
}

func TestANamedFontWeightIsItsNumber(t *testing.T) {
	for name, c := range map[string]struct{ design, code, want string }{
		"bold":              {"Bold", "700", ""},
		"a word on each":    {"Regular", "normal", ""},
		"two words":         {"Semi Bold", "600", ""},
		"another name":      {"demi-bold", "600", ""},
		"extra light":       {"ExtraLight", "200", ""},
		"a number, a word":  {"700", "bold", ""},
		"both italic":       {"Bold Italic", "700 italic", ""},
		"another weight":    {"Bold", "600", "token w: design Bold, code 600 (a.css)"},
		"another word":      {"Medium", "bold", "token w: design Medium, code bold (a.css)"},
		"a relative weight": {"Bold", "bolder", "token w: design Bold, code bolder (a.css)"},
		"italic, other":     {"Bold Italic", "400", "token w: design Bold Italic, code 400 (a.css)"},
		"italic, unsaid":    {"Bold Italic", "700", "tokens whose values cannot be compared: w"},
	} {
		t.Run(name, func(t *testing.T) {
			rep := check(t, map[string]string{"a.css": ":root { --w: " + c.code + "; }"}, designFile(dtcg("w", "fontWeights", c.design)))
			testkit.Equal(t, "report", lines(rep), c.want)
		})
	}
	rep := check(t, map[string]string{"a.css": ":root { --w: 700; }"}, designFile(dtcg("w", "other", "Bold")))
	testkit.Equal(t, "a word of another type", len(rep.Differences), 1)
}

// Penpot writes a path as "Brand / Colors", and a designer a name as "Icon - Button": more than one separator is
// still one, so the two ways the code writes the name are both that name.
func TestSeveralSeparatorsAreOne(t *testing.T) {
	const tone = `export const X = ({ tone }) => <b>{tone}</b>;`
	for name, c := range map[string]struct {
		files map[string]string
		body  string
	}{
		"a path with spaces":  {map[string]string{"a.css": ":root { --brand-colors-accent: 1; --brandColorsAccent: 1; }"}, designFile(spacing("Brand / Colors/Accent", "1"))},
		"a doubled separator": {map[string]string{"a.css": ":root { --color-primary: 1; --colorPrimary: 1; }"}, designFile(spacing("color..primary", "1") + "," + spacing(" Color / Primary ", "1"))},
		"a component":         {map[string]string{"icon-button.tsx": tone, "IconButton.tsx": tone}, designFile("", variant("1", "Icon - Button", "tone", "x"), variant("2", "Icon  Button", "tone", "x"))},
	} {
		t.Run(name, func(t *testing.T) {
			rep := check(t, c.files, c.body)
			testkit.Equal(t, "report", lines(rep), "")
			testkit.Equal(t, "incomplete", rep.Incomplete, false)
		})
	}
	for name, want := range map[string]string{"space.-1": "space--1", "Grid - 1": "grid--1", "-a--b-": "a-b", "Brand / Colors/OnAccent": "brand-colors-on-accent", "--": ""} {
		testkit.Equal(t, name, spelled(name), want)
	}
}

// CSS knows a custom property only by its exact name. A var() that names none says nothing about the value, and the
// note says which name it is, and which one the code has that looks like it.
func TestAVarOfAnUnknownPropertyIsNamed(t *testing.T) {
	const note = "tokens set with var() of a custom property that the style files do not define: "
	for name, c := range map[string]struct{ css, want string }{
		"another spelling":   {"--blue-500: 6px; --t: var(--blue500)", note + "t (var(--blue500) in a.css; the code has --blue-500)"},
		"capitals":           {"--blue-500: 6px; --t: var( --Blue-500 )", note + "t (var(--Blue-500) in a.css; the code has --blue-500)"},
		"nothing like it":    {"--t: var(--gone)", note + "t (var(--gone) in a.css)"},
		"through another":    {"--blue-500: 6px; --u: var(--blue_500); --t: var(--u)", note + "t (var(--blue_500) in a.css; the code has --blue-500)"},
		"one theme of two":   {"--t: 6px; } .dark { --t: var(--gone)", "tokens that agree in one definition and not in all (themes are not told apart): t\n" + note + "t (var(--gone) in a.css)"},
		"beside a known one": {"--a: 1px; --t: calc(var(--a) + var(--gone))", note + "t (var(--gone) in a.css)"},
		"a fallback":         {"--t: var(--gone, 6px)", ""},
		"the exact name":     {"--blue-500: 6px; --t: var(--blue-500)", ""},
		"a loop":             {"--t: var(--t)", "tokens whose values cannot be compared: t"},
	} {
		t.Run(name, func(t *testing.T) {
			rep := check(t, map[string]string{"a.css": ":root { " + c.css + "; }"}, designFile(spacing("t", "6")))
			testkit.Equal(t, "report", lines(rep), c.want)
			testkit.Equal(t, "incomplete", rep.Incomplete, false)
		})
	}
}
