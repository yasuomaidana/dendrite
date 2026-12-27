package drift

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
)

const (
	incompleteText = "This list is incomplete: a part of the design or of the code could not be compared. `dendrite chronos design check` says which."
	earlierText    = "Listed by an earlier check and not compared this time:"
)

// Comment is the text that keeps the differences on a ticket, empty when there are none, and a mark that changes with
// it. listed is the text the ticket has now: when the check is not complete, the differences in it that were not
// compared again stay in the list.
func (r *Report) Comment(listed string) (mark, text string) {
	text = r.Summary()
	if text == "" || !r.Incomplete {
		return r.Fingerprint(), text
	}
	text += "\n" + incompleteText
	if kept := r.notCompared(listed); len(kept) > 0 {
		text += "\n" + earlierText + "\n" + strings.Join(kept, "\n")
	}
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:6]), text
}

// notCompared are the lines of an earlier list whose token or prop this check says nothing about.
func (r *Report) notCompared(listed string) (kept []string) {
	for _, line := range strings.Split(listed, "\n") {
		line = strings.TrimSpace(line)
		known := func(name string) bool { return strings.HasPrefix(line, "- "+name+": design ") }
		if strings.HasPrefix(line, "- ") && strings.Contains(line, ": design ") && !slices.ContainsFunc(r.compared, known) {
			kept = append(kept, line)
		}
	}
	return kept
}
