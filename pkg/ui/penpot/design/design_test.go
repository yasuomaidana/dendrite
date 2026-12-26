package design

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	liveFile   = "f7dcf6aa-eeea-81a8-8009-25867ec1bf36"
	livePage   = "f7dcf6aa-eeea-81a8-8009-25867ec1bf37"
	liveButton = "f095ed27-5dcc-46b8-912d-650ba638cdc1" // the variant container
	livePrim   = "72969042-a33f-4fa6-8812-9d1168198c49" // the board of its "primary" variant
	missing    = "00000000-0000-0000-0000-0000000000ff"
)

// liveJSON is the answer of a running Penpot to get-file for the dendrite-scratch file.
func liveJSON(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "penpottest", "testdata", "get-file-"+liveFile+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func parsed(t *testing.T, data string) File {
	t.Helper()
	f, err := Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func boardNamed(t *testing.T, f File, name string) Frame {
	t.Helper()
	for _, b := range f.Frames {
		if b.Name == name {
			return b
		}
	}
	t.Fatalf("no board %q in %+v", name, f.Frames)
	return Frame{}
}

func TestParseReadsTheTokensOfALiveFile(t *testing.T) {
	f := parsed(t, string(liveJSON(t)))
	if f.ID != liveFile || f.Name != "dendrite-scratch" || f.Revn != 16 || !reflect.DeepEqual(f.ActiveSets, []string{"brand"}) {
		t.Errorf("file = %s %s r%d active %v", f.ID, f.Name, f.Revn, f.ActiveSets)
	}
	want := []Token{
		{Name: "color.on-primary", Type: "color", Value: "{color.white}", Resolved: "#FFFFFF", Set: "brand"},
		{Name: "color.primary", Type: "color", Value: "#3366FF", Set: "brand", Description: "Main action"},
		{Name: "color.white", Type: "color", Value: "#FFFFFF", Set: "brand"},
		{Name: "font.body", Type: "fontFamilies", Value: "Inter, Arial", Set: "brand"},
		{Name: "font.body2", Type: "fontFamilies", Value: "Inter, Arial", Set: "brand"},
		{Name: "radius.md", Type: "borderRadius", Value: "8", Set: "brand"},
		{Name: "space.sm", Type: "spacing", Value: "{radius.md} * 2", Resolved: "8 * 2", Set: "brand"},
		{Name: "color.primary", Type: "color", Value: "#99BBFF", Set: "theme/dark"},
		{Name: "Brand/Accent", Type: "color", Value: "#FF6600"},
		{Name: "Text/Body", Type: "typography", Value: "sourcesanspro 14/1.2 400"},
	}
	if !reflect.DeepEqual(f.Tokens, want) {
		t.Errorf("tokens =\n%+v\nwant\n%+v", f.Tokens, want)
	}
}

func TestParseGroupsTheVariantsOfALiveComponent(t *testing.T) {
	want := []Component{{ID: liveButton, Name: "Button", PageID: livePage, FrameID: liveButton,
		Props: []Prop{{Name: "variant", Values: []string{"ghost", "primary"}}},
		Variants: []Variant{
			{ID: "103d2a3e-6dca-46a6-a52a-cd6210455615", FrameID: "c949c5c8-3678-4f70-b9bc-0c49d03bbda6", Values: map[string]string{"variant": "ghost"}},
			{ID: "74586453-2757-49ab-9dc8-d5349f4a1d30", FrameID: livePrim, Values: map[string]string{"variant": "primary"}},
		}}}
	if got := parsed(t, string(liveJSON(t))).Components; !reflect.DeepEqual(got, want) {
		t.Errorf("components =\n%+v\nwant\n%+v", got, want)
	}
}

func TestParseReadsTheBoardsOfALiveFile(t *testing.T) {
	f := parsed(t, string(liveJSON(t)))
	var names []string
	for _, b := range f.Frames {
		names = append(names, b.Name)
	}
	if want := []string{"Button", "Button", "Button", "Checkout", "Button"}; !reflect.DeepEqual(names, want) {
		t.Errorf("boards = %v", names)
	}
	button := f.Frames[0]
	if want := []string{"Brand/Accent", "Text/Body", "color.on-primary", "color.primary", "radius.md"}; !reflect.DeepEqual(button.Tokens, want) {
		t.Errorf("tokens of the component = %v", button.Tokens)
	}
	checkout := boardNamed(t, f, "Checkout")
	if checkout.Page != "Page 1" || checkout.PageID != livePage || checkout.Width != 400 || checkout.Height != 300 {
		t.Errorf("checkout = %+v", checkout)
	}
	if !reflect.DeepEqual(checkout.Tokens, []string{"color.primary", "space.sm"}) || !reflect.DeepEqual(checkout.Components, []string{liveButton}) {
		t.Errorf("checkout uses %v and %v", checkout.Tokens, checkout.Components)
	}
}

func TestParseRefusesWhatIsNotAPenpotFile(t *testing.T) {
	for name, data := range map[string]string{
		"not JSON":        `<html>`,
		"no file":         `{"type":"x"}`,
		"broken metadata": `{"id":"f","data":{"tokensLib":{"$metadata":[]}}}`,
		"broken set":      `{"id":"f","data":{"tokensLib":{"a":7}}}`,
	} {
		if f, err := Parse([]byte(data)); err == nil {
			t.Errorf("%s: parsed as %+v", name, f)
		}
	}
}

// twoSets is a file whose sets a and b both define c; metadata follows the sets.
func twoSets(t *testing.T, metadata string) File {
	t.Helper()
	return parsed(t, `{"id":"f","data":{"tokensLib":{
		"b":{"c":{"$value":"2","$type":"number"},"loop":{"$value":"{loop}","$type":"number"},"size":{"$value":14,"$type":"number"},"none":{"$value":null,"$type":"number"},
		     "sh":{"$value":{"x":1},"$type":"shadow"},"gone":{"$value":"{nowhere}","$type":"number"},"note":"text"},
		"a":{"c":{"$value":"1","$type":"number"},"ref":{"$value":"{c}+{c}","$type":"number"}}`+metadata+`}}}`)
}

const bothActive = `,"$metadata":{"tokenSetOrder":["a","b","deleted"],"activeSets":["a","b"]}`

func TestTheDefinitionOfTheLastActiveSetCounts(t *testing.T) {
	one, two := Token{Name: "c", Type: "number", Value: "1", Set: "a"}, Token{Name: "c", Type: "number", Value: "2", Set: "b"}
	for name, c := range map[string]struct {
		metadata, ref string
		want          []Token
	}{
		"no active set": {"", "1+1", []Token{one, two}},
		"both active":   {bothActive, "2+2", []Token{two}},
	} {
		f := twoSets(t, c.metadata)
		if got := f.Definitions("c"); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: definitions = %+v", name, got)
		}
		if got := f.Definitions("ref"); len(got) != 1 || got[0].Resolved != c.ref {
			t.Errorf("%s: ref = %+v, want it resolved to %s", name, got, c.ref)
		}
	}
}

func TestValuesOfEveryKindAreText(t *testing.T) {
	f := twoSets(t, bothActive)
	for name, want := range map[string]string{"loop": "{loop}", "gone": "{nowhere}", "size": "14", "none": "", "sh": `{"x":1}`} {
		if got := f.Definitions(name); len(got) != 1 || got[0].Value != want || got[0].Resolved != "" {
			t.Errorf("%s = %+v, want %q", name, got, want)
		}
	}
}

func TestLibraryAssetsAndPlainComponents(t *testing.T) {
	f := parsed(t, `{"id":"f","data":{
		"colors":{"1":{"id":"1","name":"Half","color":"#000000","opacity":0.5},"2":{"id":"2","name":"Fade","path":"","gradient":{}}},
		"typographies":{"3":{"id":"3","name":"Quote","fontFamily":"Inter","fontSize":12,"lineHeight":1,"fontWeight":700,"fontStyle":"italic"}},
		"components":{"a":{"id":"a","name":"Card","path":"Layout","mainInstanceId":"m","mainInstancePage":"p"},"0":{"id":"0","name":"Card","path":"Layout"},"z":{"id":"z","name":"Old","deleted":true}},
		"pages":["p"],"pagesIndex":{"p":{"name":"P","objects":{
			"00000000-0000-0000-0000-000000000000":{"type":"frame","shapes":["x","lost"]},
			"x":{"id":"x","type":"frame","name":"X","shapes":["x","y"],"componentId":"z","strokes":[{"strokeColorRefId":"1"}]},
			"y":{"id":"y","type":"rect","componentId":"a","componentFile":"another file","fills":[{"fillColorRefId":"in a library"}]}}}}}}`)
	want := []Token{{Name: "Fade", Type: "color", Value: "gradient or image"}, {Name: "Half", Type: "color", Value: "#000000 50%"}, {Name: "Quote", Type: "typography", Value: "Inter 12/1 700 italic"}}
	if !reflect.DeepEqual(f.Tokens, want) {
		t.Errorf("assets = %+v", f.Tokens)
	}
	if len(f.Components) != 2 || f.Components[0].ID != "0" || f.Components[1].Name != "Layout/Card" || f.Components[1].FrameID != "m" || f.Components[1].Variants != nil {
		t.Errorf("components = %+v", f.Components)
	}
	if len(f.Frames) != 1 || !reflect.DeepEqual(f.Frames[0].Tokens, []string{"Half"}) || f.Frames[0].Components != nil {
		t.Errorf("frames = %+v", f.Frames)
	}
}

func TestAliasesThatMultiplyStayAsWritten(t *testing.T) {
	var toks []string
	for i := range 6 { // each level repeats the next ten times: a million copies of t6
		toks = append(toks, fmt.Sprintf(`"t%d":{"$value":"%s","$type":"number"}`, i, strings.Repeat(fmt.Sprintf("{t%d}", i+1), 10)))
	}
	f := parsed(t, `{"id":"f","data":{"tokensLib":{"s":{`+strings.Join(toks, ",")+`,"t6":{"$value":"1","$type":"number"}}}}}`)
	if got := f.Definitions("t0")[0]; got.Resolved != "" {
		t.Errorf("a value that grows without end was resolved to %d bytes", len(got.Resolved))
	}
	if got := f.Definitions("t4")[0]; got.Resolved != strings.Repeat("1", 100) {
		t.Errorf("t4 = %q", got.Resolved)
	}
}

func TestFieldsOfACompositeValue(t *testing.T) {
	for value, want := range map[string]map[string]string{
		`{"fontFamily":["Inter","Arial"],"fontSize":"24","bold":true}`: {"fontFamily": "Inter, Arial", "fontSize": "24", "bold": "true"},
		`{"blur":"2","color":"{color.shadow}"}`:                        {"blur": "2", "color": "{color.shadow}"},
		`{"blur":"2"}, {"blur":"4"}`:                                   nil, // two shadows have no single set of fields
		`{color.white}`:                                                nil,
		`{radius.md} * 2`:                                              nil,
		`#FFFFFF`:                                                      nil,
		`null`:                                                         nil,
		``:                                                             nil,
	} {
		if got := (Token{Value: value}).Fields(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", value, got, want)
		}
	}
}
