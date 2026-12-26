package drift

import (
	"testing"

	"Dendrite/pkg/testkit"
)

func TestCommentKeepsWhatWasNotComparedAgain(t *testing.T) {
	differ := []Difference{{Kind: "token", Name: "a", Design: "1", Code: "2"}}
	const list = "The Penpot design and the code differ in 1 place(s):\n- token a: design 1, code 2"
	const listed = "[dendrite:drift 0a] The Penpot design and the code differ in 45 place(s):\n- token a: design 1, code 9\n- token ab: design 1, code 2\n- prop B.x: design y, code none\n- and 5 more\n\nsession -"
	for name, c := range map[string]struct {
		rep  Report
		want string
	}{
		"complete":              {Report{Differences: differ}, list},
		"nothing left":          {Report{Incomplete: true}, ""},
		"incomplete":            {Report{Differences: differ, Incomplete: true, compared: []string{"token a", "token ab", "prop B.x"}}, list + "\n" + incompleteText},
		"incomplete, some left": {Report{Differences: differ, Incomplete: true, compared: []string{"token a", "prop B.x"}}, list + "\n" + incompleteText + "\n" + earlierText + "\n- token ab: design 1, code 2"},
	} {
		t.Run(name, func(t *testing.T) {
			mark, text := c.rep.Comment(listed)
			testkit.Equal(t, "text", text, c.want)
			testkit.Equal(t, "length of the mark", len(mark), 12)
			again, same := c.rep.Comment(text)
			if name != "complete" && c.want != "" && (again != mark || same != text) {
				t.Errorf("the same check gave %s %q, then %s %q", mark, text, again, same)
			}
			testkit.Equal(t, "the mark of a complete list", mark == c.rep.Fingerprint(), !c.rep.Incomplete || c.want == "")
		})
	}
}
