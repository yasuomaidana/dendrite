package decompose

import (
	"regexp"
	"strings"
)

// fragmentBreak splits a description into fragments: lines, sentences and "and then" joins.
var fragmentBreak = regexp.MustCompile(`(?i)\n+|[.;!?](?:\s+|$)|,?\s+and then\s+`)

// inlineKeyword is a Gherkin keyword after a comma ("..., when they log in"): a fragment starts there and
// keeps its keyword.
var inlineKeyword = regexp.MustCompile(`(?i),\s*(given|when|then|and|but)\s+`)

// leadingKeyword is a Gherkin keyword at the start of a fragment.
var leadingKeyword = regexp.MustCompile(`(?i)^(given|when|then|and|but)\s+`)

// checkWords mark a fragment without a keyword as a check.
var checkWords = regexp.MustCompile(`(?i)\b(should|sees?|expects?|shows?|displays?|returns?|is shown|appears?)\b`)

// targetKinds by the words that suggest them, tried in order; anything else is "other".
var kindWords = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"ui", regexp.MustCompile(`(?i)\b(page|button|click|screen|form|field|link|menu|modal|dashboard|login|log in|sign in|log out)\b`)},
	{"http", regexp.MustCompile(`(?i)\b(api|endpoint|request|response|status|http|get|post|put|delete)\b`)},
	{"db", regexp.MustCompile(`(?i)\b(database|db|table|row|record|query)\b`)},
	{"cli", regexp.MustCompile(`(?i)\b(command|cli|terminal|flag|exit code)\b`)},
}

// Split is the degraded rung: it breaks description into steps with rules instead of a model. And and But take
// the previous keyword; a fragment without one is a check when it says so (should, sees, returns, ...) and an
// action otherwise. Every step has low confidence.
func Split(description string) []Step {
	var steps []Step
	previous := "given"
	description = inlineKeyword.ReplaceAllString(description, "\n$1 ")
	for _, fragment := range fragmentBreak.Split(description, -1) {
		fragment = strings.TrimSpace(fragment)
		if fragment == "" {
			continue
		}
		keyword, rest := keywordOf(fragment, previous)
		steps = append(steps, splitStep(keyword, rest))
		previous = keyword
	}
	return steps
}

// keywordOf reads the fragment's keyword and returns the text after it.
func keywordOf(fragment, previous string) (string, string) {
	m := leadingKeyword.FindStringSubmatch(fragment)
	if m == nil {
		if checkWords.MatchString(fragment) {
			return "then", fragment
		}
		return "when", fragment
	}
	rest := strings.TrimSpace(fragment[len(m[0]):])
	switch kw := strings.ToLower(m[1]); kw {
	case "and", "but":
		return previous, rest
	default:
		return kw, rest
	}
}

// splitStep makes the first word the action and the rest the target.
func splitStep(keyword, text string) Step {
	action, target, _ := strings.Cut(text, " ")
	if strings.TrimSpace(target) == "" {
		target = action
	}
	step := Step{
		Keyword:    keyword,
		Action:     strings.ToLower(action),
		Target:     Target{Kind: kindOf(text), Name: strings.TrimSpace(target)},
		Confidence: "low",
	}
	if keyword == "then" {
		step.ExpectedAssertion = text
	}
	return step
}

func kindOf(text string) string {
	for _, k := range kindWords {
		if k.re.MatchString(text) {
			return k.kind
		}
	}
	return "other"
}
