package drift

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/rpc"
)

const fileID = "f7dcf6aa-eeea-81a8-8009-25867ec1bf36"

// penpotServing is a Penpot that answers every get-file with body.
func penpotServing(t *testing.T, status int, body string) func() (design.Caller, error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return func() (design.Caller, error) { return rpc.New(srv.URL, "secret-token", srv.Client()) }
}

// designFile is a get-file answer with one active token set and the components, given as name=>variant values.
func designFile(tokens string, components ...string) string {
	return fmt.Sprintf(`{"id":%q,"name":"UI library","revn":3,"data":{"tokensLib":{"brand":{%s},"$metadata":{"tokenSetOrder":["brand"],"activeSets":["brand"]}},"components":{%s}}}`,
		fileID, tokens, strings.Join(components, ","))
}

// dtcg is one DTCG token.
func dtcg(name, kind, value string) string {
	return fmt.Sprintf(`%q:{"$type":%q,"$value":%q}`, name, kind, value)
}

// variant is one Penpot component of the group named name.
func variant(id, name, prop, value string) string {
	return fmt.Sprintf(`%q:{"id":%q,"name":%q,"path":"","variantId":%q,"variantProperties":[{"name":%q,"value":%q}]}`, id, id, name, "group-"+name, prop, value)
}

// project is a new directory with the files, in the git repository all tests share.
func project(t *testing.T, files map[string]string) string {
	t.Helper()
	dir, err := os.MkdirTemp(repository, "project")
	testkit.Check(t, err)
	for name, content := range files {
		testkit.WriteFile(t, filepath.Join(dir, name), content, 0o644)
	}
	return dir
}

func check(t *testing.T, files map[string]string, body string) *Report {
	t.Helper()
	return Check(context.Background(), project(t, files), []design.Link{{FileID: fileID}}, penpotServing(t, http.StatusOK, body))
}

const svelteButton = `<script lang="ts">
  let { variant = "primary", label }: { variant?: string; label: string } = $props();
</script>
<button class="hover:bg-blue-500 focus:ring-2">{label}</button>`

func TestCheckNamesTheTokenOrPropAndBothValues(t *testing.T) {
	rep := check(t, map[string]string{
		"src/app.css":       ":root {\n  --color-primary: #ff0000;\n  --radius-md: 8px;\n}\n",
		"src/Button.svelte": svelteButton,
	}, designFile(
		dtcg("color.primary", "color", "#3366FF")+","+dtcg("radius.md", "borderRadius", "8")+","+dtcg("space.sm", "spacing", "{radius.md} * 2"),
		variant("1", "Button", "variant", "primary"), variant("2", "Button", "variant", "ghost"),
		variant("3", "Button", "size", "small"), variant("4", "Button", "State", "Hover"), variant("5", "Button", "State", "Default")))
	if rep.Incomplete || len(rep.Notes) != 0 {
		t.Errorf("report = %+v", rep)
	}
	testkit.Equal(t, "summary", rep.Summary(), "The Penpot design and the code differ in 3 place(s):\n"+
		"- prop Button.size: design small, code no such prop: it has label, variant (src/Button.svelte)\n"+
		"- token color.primary: design #3366FF, code #ff0000 (src/app.css)\n"+
		"- token space.sm: design {radius.md} * 2 -> 8 * 2, code not defined")
}

// The back-sync writes the state of the code into the annotations; that is no part of the design that is compared.
func TestAnAnnotationIsNeverDrift(t *testing.T) {
	const note = `"annotation":"Use it once.\n\n[dendrite]\nImplemented: old/Button.svelte\nProps: size, gone\n[/dendrite]",`
	files := map[string]string{"a.css": ":root{--a:1}", "Button.svelte": svelteButton, "Card.svelte": "<p>static</p>"}
	for prop, differences := range map[string]int{"variant": 0, "size": 1} {
		plain := designFile(dtcg("a", "spacing", "1"), variant("1", "Button", prop, "small"), `"2":{"id":"2","name":"Card","path":""}`)
		annotated := strings.ReplaceAll(plain, `"path":"`, note+`"path":"`)
		testkit.Equal(t, "annotated components", strings.Count(annotated, "[/dendrite]"), 2)
		before, after := check(t, files, plain), check(t, files, annotated)
		if len(before.Differences) != differences || len(after.Notes) != 0 || after.Incomplete {
			t.Errorf("%s: %+v, annotated %+v", prop, before, after)
		}
		testkit.Equal(t, "summary", after.Summary(), before.Summary())
		testkit.Equal(t, "fingerprint", after.Fingerprint(), before.Fingerprint())
	}
}

func TestCheckAcceptsTheSameValueInAnotherNotation(t *testing.T) {
	for name, c := range map[string]struct{ kind, design, code string }{
		"case of a hex colour":         {"color", "#3366FF", "#3366ff"},
		"short hex colour":             {"color", "#fff", "#FFFFFF"},
		"short hex colour with alpha":  {"color", "#ffff", "#FFFFFF"},
		"opaque alpha":                 {"color", "#3366FF", "#3366ffff"},
		"rgb()":                        {"color", "#3366FF", "rgb(51, 102, 255)"},
		"rgba()":                       {"color", "#00000080", "rgba(0,0,0,0.5)"},
		"rgb() with a percent alpha":   {"color", "#00000080", "rgb(0 0 0 / 50%)"},
		"px":                           {"spacing", "8", "8px"},
		"rem":                          {"spacing", "8", "0.5rem"},
		"arithmetic in the design":     {"spacing", "8 * 2", "16px"},
		"calc() in the code":           {"spacing", "12", "calc(1rem - 4px)"},
		"percent":                      {"opacity", "50%", "0.5"},
		"important":                    {"spacing", "8", "8px !important"},
		"var() in the code":            {"color", "#FFFFFF", "var(--color-white)"},
		"var() with a fallback":        {"color", "#FFFFFF", "var(--color-white, #000)"},
		"the fallback of var()":        {"color", "#FFFFFF", "var(--gone, #fff)"},
		"quoted font names":            {"fontFamilies", "Inter, Arial", `"Inter",Arial`},
		"more fallback fonts":          {"fontFamilies", "Inter", `Inter, system-ui`},
		"text that is not a number":    {"other", "Bold", "bold"},
		"a commented-out other colour": {"color", "#3366FF", "#3366ff; /* --t-x: #000; */ --y: 1"},
	} {
		t.Run(name, func(t *testing.T) {
			rep := check(t, map[string]string{"a.css": ":root { --color-white: #fff; --t-x: " + c.code + "; }"}, designFile(dtcg("t.x", c.kind, c.design)))
			if len(rep.Differences)+len(rep.Notes) != 0 {
				t.Errorf("%+v", rep)
			}
		})
	}
}

func TestCheckReportsAnotherValue(t *testing.T) {
	for name, c := range map[string]struct{ kind, design, code string }{
		"length":         {"spacing", "8", "10px"},
		"unit":           {"spacing", "8", "1em"},
		"division by 0":  {"spacing", "8", "calc(8px / 0)"},
		"font":           {"fontFamilies", "Inter, Arial", "Inter"},
		"alpha":          {"color", "#3366FF80", "#3366ff"},
		"out of a range": {"spacing", "8", strings.Repeat("9", 150)},
	} {
		t.Run(name, func(t *testing.T) {
			rep := check(t, map[string]string{"a.css": ":root { --t-x: " + c.code + " }"}, designFile(dtcg("t.x", c.kind, c.design)))
			if len(rep.Differences) != 1 || !strings.HasSuffix(rep.Differences[0].Code, "(a.css)") {
				t.Errorf("%+v", rep)
			}
		})
	}
}

func TestWhatCannotBeComparedIsANoteAndNotDrift(t *testing.T) {
	big := strings.Repeat("x", 3000)
	for name, c := range map[string]struct{ tokens, css, want string }{
		"aliases that bring in too much": {dtcg("big", "other", big) + "," + dtcg("t.x", "other", "{big} {big}"), "--big: " + big + "; --t-x: 1", "t.x"},
		"an unknown alias":               {dtcg("t.x", "color", "{gone}"), "--t-x: #000", "t.x"},
		"a shadow object":                {`"t.x":{"$type":"shadow","$value":[{"blur":"2"}]}`, "--t-x: 0 0 2px #000", "t.x"},
		"a colour in another space":      {dtcg("t.x", "color", "#3366FF"), "--t-x: oklch(0.6 0.2 260)", "t.x"},
		"an unknown var()":               {dtcg("t.x", "color", "#3366FF"), "--t-x: var(--gone)", "t.x"},
		"one theme of the code differs":  {dtcg("t.x", "color", "#3366FF"), "--t-x: #3366ff; } .dark { --t-x: #99bbff", "agree in one definition and not in all"},
		"one theme differs by var()":     {dtcg("t.x", "color", "#3366FF"), "--a: #3366ff; --t-x: var(--a); } .dark { --a: #99bbff", "agree in one definition and not in all"},
		"one theme cannot be compared":   {dtcg("t.x", "color", "#3366FF"), "--t-x: #3366ff; } .dark { --t-x: oklch(0.6 0.2 260)", "agree in one definition and not in all"},
		"a Sass variable":                {dtcg("t.x", "color", "#3366FF") + "," + dtcg("t.y", "spacing", "1"), "--t-y: 1; --t-x: #{$primary}", "cannot be compared: t.x"},
		"a var() loop":                   {dtcg("t.x", "color", "#3366FF"), "--t-x: var(--t-x)", "t.x"},
		"no token of the design in code": {dtcg("t.x", "color", "#3366FF"), "--other: 1", "none of the design's tokens"},
	} {
		t.Run(name, func(t *testing.T) {
			rep := check(t, map[string]string{"a.css": ":root { " + c.css + "; }"}, designFile(c.tokens))
			if len(rep.Differences) != 0 || len(rep.Notes) != 1 || !strings.Contains(rep.Notes[0], c.want) || rep.Incomplete {
				t.Errorf("%+v", rep)
			}
		})
	}
}

// Two sets define the token and none is active, so every definition of the design counts.
func TestADefinitionOnlyTheDesignHasIsANote(t *testing.T) {
	body := fmt.Sprintf(`{"id":%q,"name":"UI","revn":3,"data":{"tokensLib":{"light":{%s},"dark":{%s},"$metadata":{"tokenSetOrder":["light","dark"],"activeSets":[]}},"components":{}}}`,
		fileID, dtcg("t.x", "color", "#ffffff"), dtcg("t.x", "color", "#000000"))
	for css, notes := range map[string]int{":root{--t-x:#fff}": 1, ":root{--t-x:#fff} .dark{--t-x:#000}": 0} {
		if rep := check(t, map[string]string{"a.css": css}, body); len(rep.Differences) != 0 || len(rep.Notes) != notes {
			t.Errorf("%s: %+v", css, rep)
		}
	}
}

func TestAPropTheFileDoesNotShowIsANoteAndNotDrift(t *testing.T) {
	for name, source := range map[string]string{
		"a type of another file": `import type { ButtonProps } from "./types"; export function Button(props: ButtonProps) { return <b>{props.label}</b>; }`,
		"forwardRef":             `const Icon = ({ name }) => <i>{name}</i>; export const Button = React.forwardRef<HTMLButtonElement, P>(({ label }, ref) => <b ref={ref}>{label}</b>);`,
		"the rest of the props":  `export function Button({ label, ...rest }: ButtonProps) { return <b {...rest}>{label}</b>; }`,
	} {
		t.Run(name, func(t *testing.T) {
			rep := check(t, map[string]string{"Button.tsx": source}, designFile("", variant("1", "Button", "size", "small")))
			incomplete(t, rep, "Button.size (Button.tsx)")
		})
	}
}

func TestStatesAreNoPropsOfTheCode(t *testing.T) {
	for source, notes := range map[string]int{
		`<b class="hover:underline">x</b>`:                           0,
		`<script>export let hover = false;</script><b>x</b>`:         0,
		`<b>x</b><style>b:hover { color: red }</style>`:              1,
		`<script>export let label;</script><button>{label}</button>`: 1,
	} {
		rep := check(t, map[string]string{"Button.svelte": source}, designFile("", variant("1", "Button", "State", "Hover"), variant("2", "Button", "State", "Default")))
		if len(rep.Differences) != 0 || len(rep.Notes) != notes {
			t.Errorf("%s: %+v", source, rep)
		}
	}
}

func TestASlowPenpotIsANoteAfterTheTimeout(t *testing.T) {
	prev := readTimeout
	readTimeout = 50 * time.Millisecond
	t.Cleanup(func() { readTimeout = prev })
	testkit.Equal(t, "limit", prev, 10*time.Second)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // the server sees the client leave only after the body is read
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	open := func() (design.Caller, error) { return rpc.New(srv.URL, "secret-token", srv.Client()) }
	incomplete(t, Check(context.Background(), t.TempDir(), []design.Link{{FileID: fileID}}, open), "deadline exceeded")
}

func TestComponentsWithoutAFileOrPropsAreNotDrift(t *testing.T) {
	files := map[string]string{"ui/icon-button/index.tsx": `export const IconButton = ({ tone }) => <b>{tone}</b>;`, "ui/Tag.stories.tsx": "export {}"}
	rep := check(t, files, designFile("", variant("1", "Icon Button", "Tone", "info"), variant("2", "Tag", "tone", "info"),
		`"3":{"id":"3","name":"Logo","path":"Brand"}`))
	if len(rep.Differences) != 0 || len(rep.Notes) != 1 || !strings.Contains(rep.Notes[0], "Tag") || strings.Contains(rep.Notes[0], "Icon") || strings.Contains(rep.Notes[0], "Logo") {
		t.Fatalf("%+v", rep)
	}
	rep = check(t, map[string]string{"Tag.svelte": "<p>static</p>"}, designFile("", variant("2", "Tag", "tone", "info")))
	if len(rep.Differences) != 1 || rep.Differences[0].Code != "no such prop: it has none (Tag.svelte)" {
		t.Fatalf("%+v", rep)
	}
}

func TestCheckReadsOnlyWhatTheLinkedBoardUses(t *testing.T) {
	const board = "72969042-a33f-4fa6-8812-9d1168198c49"
	body := strings.Replace(designFile(dtcg("a", "spacing", "1")+","+dtcg("b", "spacing", "2")), `"components"`,
		`"pages":["p"],"pagesIndex":{"p":{"id":"p","name":"Page","objects":{"00000000-0000-0000-0000-000000000000":{"type":"frame","shapes":["`+board+`"]},"`+board+`":{"id":"`+board+`","name":"Card","type":"frame","appliedTokens":{"p1":"a","p2":"shared"}}}}},"components"`, 1)
	open := penpotServing(t, http.StatusOK, body)
	dir := project(t, map[string]string{"a.css": ":root{--a:9;--b:9}"})
	link := design.Link{FileID: fileID, FrameID: board}
	rep := Check(context.Background(), dir, []design.Link{link, {FileID: fileID, FrameID: board, AC: "AC-1"}, {FileID: fileID, FrameID: "gone"}}, open)
	if len(rep.Differences) != 1 || rep.Differences[0].Name != "a" || !rep.Incomplete || len(rep.Notes) != 1 || !strings.Contains(rep.Notes[0], "gone") {
		t.Errorf("%+v", rep)
	}
}

func TestADifferenceInOneFileIsNotHiddenByAnother(t *testing.T) {
	answers := []string{designFile(dtcg("a", "spacing", "1")), designFile(dtcg("a", "spacing", "2"))}
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(answers[n]))
		n++
	}))
	defer srv.Close()
	open := func() (design.Caller, error) { return rpc.New(srv.URL, "k", srv.Client()) }
	rep := Check(context.Background(), project(t, map[string]string{"a.css": ":root{--a:2}"}), []design.Link{{FileID: "one"}, {FileID: "two"}}, open)
	if len(rep.Differences) != 1 || rep.Differences[0].Design != "1" {
		t.Errorf("%+v", rep)
	}
}

// incomplete checks that the report has no differences and one note with want, and does not leak the token.
func incomplete(t *testing.T, rep *Report, want string) {
	t.Helper()
	if rep == nil || !rep.Incomplete || len(rep.Differences) != 0 || len(rep.Notes) != 1 || !strings.Contains(rep.Notes[0], want) || strings.Contains(rep.Notes[0], "secret-token") {
		t.Errorf("%+v, want one note with %q", rep, want)
	}
}

func TestWhatCannotBeReadIsANote(t *testing.T) {
	ctx, links := context.Background(), []design.Link{{FileID: fileID}}
	dir := project(t, map[string]string{"a.css": ":root{--a:1}"})
	if rep := Check(ctx, dir, nil, nil); rep != nil {
		t.Errorf("nothing is linked: %+v", rep)
	}
	incomplete(t, Check(ctx, dir, links, func() (design.Caller, error) { return nil, errors.New("no token") }), "Penpot design not read: no token")
	incomplete(t, Check(ctx, dir, links, penpotServing(t, http.StatusNotFound, `{"type":"not-found"}`)), "not-found")
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	incomplete(t, Check(ctx, dir, links, func() (design.Caller, error) { return rpc.New(down.URL, "secret-token", nil) }), "refused")
	incomplete(t, Check(ctx, t.TempDir(), links, penpotServing(t, http.StatusOK, designFile(dtcg("a", "spacing", "2")))), "the code was not read")
}

func TestAFileThatCannotBeReadIsANote(t *testing.T) {
	dir := project(t, map[string]string{"a.css": ":root{--a:1}", "deleted.css": ""})
	testkit.Git(t, dir, "add", ".") // git still lists a tracked file that was deleted
	testkit.Check(t, os.Remove(filepath.Join(dir, "deleted.css")))
	for _, name := range []string{"folder.css", "Tag.tsx"} { // a link to a directory cannot be read as a file
		testkit.Check(t, os.Symlink(t.TempDir(), filepath.Join(dir, name)))
	}
	rep := Check(context.Background(), dir, []design.Link{{FileID: fileID}},
		penpotServing(t, http.StatusOK, designFile(dtcg("a", "spacing", "1"), variant("1", "Tag", "tone", "info"))))
	if !rep.Incomplete || len(rep.Differences) != 0 || len(rep.Notes) != 2 || !strings.Contains(rep.Notes[0], "folder.css") || !strings.Contains(rep.Notes[1], "UI file Tag.tsx: ") {
		t.Errorf("%+v", rep)
	}
}

func TestFingerprintFollowsTheDifferences(t *testing.T) {
	a := &Report{Differences: []Difference{{Kind: "token", Name: "a", Design: "1", Code: "2"}}}
	b := &Report{Differences: []Difference{{Kind: "token", Name: "a", Design: "1", Code: "3"}}, Notes: []string{"x"}}
	if a.Fingerprint() == b.Fingerprint() || len(a.Fingerprint()) != 12 {
		t.Errorf("%s, %s", a.Fingerprint(), b.Fingerprint())
	}
	b.Differences = a.Differences
	testkit.Equal(t, "the notes do not count", b.Fingerprint(), a.Fingerprint())
}

func TestSummaryListsTheFirstDifferences(t *testing.T) {
	rep := &Report{}
	testkit.Equal(t, "no drift", rep.Summary(), "")
	for i := range maxListed + 2 {
		rep.Differences = append(rep.Differences, Difference{Kind: "token", Name: fmt.Sprint("t", i), Design: "1", Code: "2"})
	}
	got := rep.Summary()
	testkit.Contains(t, got, "The Penpot design and the code differ in 42 place(s):\n- token t0: design 1, code 2\n", "- and 2 more")
	testkit.NotContains(t, got, "t41")
}
