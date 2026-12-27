package backsync

import (
	"context"
	"strings"
	"testing"

	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/rag"
	"Dendrite/pkg/testkit"
)

func TestATypeReadsTheSameHoweverItIsFormatted(t *testing.T) {
	for want, spellings := range map[string][]string{
		"":                         {"", " \n"},
		`"a"|"b"`:                  {"\n  | 'a'\n  | 'b'", `"a" | "b"`},
		`'say "hi"'`:               {`'say "hi"'`},
		`"it's"`:                   {`'it\'s'`},
		`{id:number;a:"x y"}`:      {"{\n  id: number;\n  a: 'x y',\n}", "{ id: number; a: 'x y' }"},
		"(a:A)=>void":              {"(\n  a: A, // first\n) => void"},
		"(a:A)=>B|C":               {"(a: A) => /* none */ | B | C"},
		"Array<string>|null":       {"Array<string> | null"},
		"Map<A,B>":                 {"Map<\n  A,\n  B,\n>"},
		"readonly unique symbol[]": {"readonly unique symbol[]"},
		"'":                        {"'"}, // cut off by a parser: kept as it is
	} {
		for _, spelling := range spellings {
			testkit.Equal(t, spelling, canonicalType(spelling), want)
		}
	}
}

func TestTheDesignersTextStaysAroundTheBlock(t *testing.T) {
	for annotation, want := range map[string][2]string{
		"":                        {"", ""},
		"mine":                    {"mine", ""},
		block("x"):                {"", "x"},
		"a\n\n" + block("x"):      {"a", "x"},
		"a " + block("x") + "\nb": {"a\n\nb", "x"},
		"a [dendrite] cut off":    {"a [dendrite] cut off", ""},
	} {
		own, inner := split(annotation)
		testkit.Equal(t, annotation+": own", own, want[0])
		testkit.Equal(t, annotation+": block", inner, want[1])
	}
}

func TestTheDescriptionGetsShorterUntilItFits(t *testing.T) {
	c := component{Path: "ui/Table.tsx"}
	props := []coreclient.ComponentProp{{Name: "columns", Type: strings.Repeat("A", 60)}, {Name: "rows", Type: strings.Repeat("B", 60), Optional: true}, {Name: "size"}}
	for room, want := range map[int]string{
		300: "Implemented: ui/Table.tsx\nProps: columns: " + strings.Repeat("A", 60) + ", rows?: " + strings.Repeat("B", 60) + ", size",
		140: "Implemented: ui/Table.tsx\nProps: columns: " + strings.Repeat("A", 60) + ", and 2 more",
		70:  "Implemented: ui/Table.tsx\nProps: 3",
		20:  "",
	} {
		own := strings.Repeat("x", maxAnnotation-room)
		testkit.Equal(t, own, describe(own, c, props), want)
	}
	testkit.Equal(t, "without props", describe("", c, nil), "Implemented: ui/Table.tsx")
}

const manySource = `interface CardProps { title: string }
export function Card({ title }: CardProps) { return <Row label={title} />; }
function Row({ label }) { return <b>{label}</b>; }
export default class Panel extends React.Component<{ wide: boolean }> { render() { return null; } }
const Late = ({ when }) => <i>{when}</i>;
export { Late as Later, Late };
export const useCard = () => 1;
export const Tag = ({ text, ...rest }) => <b {...rest}>{text}</b>;
export default Tag;
`

func TestEveryExportedComponentOfAFileHasItsOwnProps(t *testing.T) {
	t.Parallel()
	p := newProject(t)
	p.commit(map[string]string{"ui/Many.tsx": manySource, "ui/Card.svelte": "", "ui/Many.test.tsx": manySource, "elsewhere/Other.tsx": buttonSource})
	ctx := context.Background()
	lib, err := readLibrary(ctx, p.root, "ui")
	testkit.Check(t, err)
	got := map[string]string{}
	for _, c := range lib.components {
		props, err := lib.props(ctx, c)
		testkit.Check(t, err)
		names := []string{}
		for _, prop := range props {
			names = append(names, prop.Name)
		}
		got[c.Name] = strings.Join(names, ",")
	}
	want := map[string]string{"Button": "label,variant", "Card": "title", "Panel": "", "Late": "when", "Tag": "text"}
	testkit.Equal(t, "components", len(got), len(want))
	for name, props := range want {
		testkit.Equal(t, name, got[name], props)
	}
}

func TestPropsThatCannotBeReadKeepTheComponentOpen(t *testing.T) {
	p, server := newProject(t), newPenpot(t)
	t.Setenv("DENDRITE_DENDRITE_CORE_BIN", "/nowhere/dendrite-core")
	t.Cleanup(coreclient.SetDefault(nil))
	rep := Run(context.Background(), p.options(server))
	if len(rep.Failures) != 1 || !strings.Contains(rep.Failures[0], "reading the props of ui/Button.tsx") || server.count("update-file") != 0 {
		t.Errorf("report = %+v", rep)
	}
}

func TestLinesOutsideTheFileAreIgnored(t *testing.T) {
	c := rag.SymbolHash{Kind: "function", StartLine: 1, EndLine: 1}
	stale := rag.SymbolHash{Kind: "class", StartLine: 2, EndLine: 9}
	testkit.Equal(t, "source", without("a\nb\nc", c, []rag.SymbolHash{c, stale}), "a\n\n")
}
