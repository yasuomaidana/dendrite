package decompose

import (
	"strings"
	"testing"

	"Dendrite/pkg/testkit"
)

// render writes steps as "keyword|action|kind|name|assertion" joined by " ; ", every step low confidence.
func render(steps []Step) string {
	parts := make([]string, len(steps))
	for i, s := range steps {
		parts[i] = strings.Join([]string{s.Keyword, s.Action, s.Target.Kind, s.Target.Name, s.ExpectedAssertion, s.Confidence}, "|")
	}
	return strings.Join(parts, " ; ")
}

func TestSplit(t *testing.T) {
	testkit.Table(t, map[string]string{
		"Given a registered user\nWhen they open the login page\nAnd submit the form\nThen they see the dashboard": "given|a|other|registered user||low ; when|they|ui|open the login page||low ; when|submit|ui|the form||low ; then|they|ui|see the dashboard|they see the dashboard|low",
		"Send a GET request to the health endpoint. The response should return status 200.":                        "when|send|http|a GET request to the health endpoint||low ; then|the|http|response should return status 200|The response should return status 200|low",
		"Insert a row into the users table and then run the export command, then check the file":                   "when|insert|db|a row into the users table||low ; when|run|cli|the export command||low ; then|check|other|the file|check the file|low",
		"Then the banner shows; but the menu stays hidden":                                                         "then|the|other|banner shows|the banner shows|low ; then|the|ui|menu stays hidden|the menu stays hidden|low",
		"Given a registered user, when they log in, then they see the dashboard":                                   "given|a|other|registered user||low ; when|they|ui|log in||low ; then|they|ui|see the dashboard|they see the dashboard|low",
		"Deploy": "when|deploy|other|Deploy||low",
		"  \n. ": "",
	}, func(in string) string { return render(Split(in)) })
}
