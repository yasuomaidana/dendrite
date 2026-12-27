package mcpserver_test

import (
	"reflect"
	"strings"
	"testing"

	"Dendrite/pkg/tracker/plane"

	. "Dendrite/pkg/mcpserver"
)

// Arguments arrive as decoded JSON: numbers are float64, lists are []interface{}, and any key may be
// missing or hold the wrong type.
func TestArgumentReaders(t *testing.T) {
	args := map[string]interface{}{
		"count": float64(3), "goInt": 4, "negative": float64(-1), "negativeInt": -1,
		"text": "hello", "empty": "", "yes": true, "ratio": 0.5,
	}
	mixed := []interface{}{" a ", "", "  ", 7, "b"}
	cases := []struct {
		name      string
		got, want interface{}
	}{
		{"int from a JSON number", PositiveIntArg(args, "count"), 3},
		{"int from a Go int", PositiveIntArg(args, "goInt"), 4},
		{"negative number is absent", PositiveIntArg(args, "negative"), 0},
		{"negative Go int is absent", PositiveIntArg(args, "negativeInt"), 0},
		{"text is not a number", PositiveIntArg(args, "text"), 0},
		{"string", StringArgOr(args, "text", "def"), "hello"},
		{"empty string takes the default", StringArgOr(args, "empty", "def"), "def"},
		{"float", FloatArgOr(args, "ratio", 0.9), 0.5},
		{"negative float takes the default", FloatArgOr(args, "negative", 0.9), 0.9},
		{"bool", BoolArgOr(args, "yes", false), true},
		{"missing bool takes the default", BoolArgOr(args, "no", true), true},
		{"list keeps only text", StringList(mixed), []string{" a ", "", "  ", "b"}},
		{"non-empty list", NonEmptyStrings(mixed), []string{" a ", "  ", "b"}},
		{"trimmed list", TrimmedStrings(mixed), []string{"a", "b"}},
		{"not a list", StringList("a"), []string(nil)},
	}
	for _, c := range cases {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: got %#v, want %#v", c.name, c.got, c.want)
		}
	}
}

func TestPlaneClientOfPrefersTheGivenClientAndReportsAMissingToken(t *testing.T) {
	given := &plane.Client{}
	if c, err := PlaneClientOf(Dependencies{PlaneClient: given}); err != nil || c != given {
		t.Errorf("given client: got %v, %v", c, err)
	}
	t.Setenv("PLANE_API_KEY", "")
	if _, err := PlaneClientOf(Dependencies{}); err == nil || !strings.Contains(err.Error(), "plane client error") {
		t.Errorf("no token: err = %v", err)
	}
}
