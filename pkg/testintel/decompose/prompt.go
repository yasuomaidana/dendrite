package decompose

import (
	"fmt"
	"strings"
)

// maxExamples is how many retrieved specs ground the prompt.
const maxExamples = 3

// systemPrompt asks for steps only, in the schema's shape.
func systemPrompt() string {
	return "You break a software test description into steps. Answer with one JSON object {\"steps\": [...]} " +
		"and nothing else. It must follow this JSON Schema:\n" + string(Schema) + "\n" +
		"keyword: given (a precondition), when (the action under test) or then (a check). " +
		"action: one verb. target: what the step acts on, with kind ui, http, db, cli, fixture or other. " +
		"expected_assertion: what must hold, empty unless keyword is then. One step per action or check."
}

// userPrompt is the description, after up to maxExamples specs of the project when there are any.
func userPrompt(description string, examples []string) string {
	var b strings.Builder
	if len(examples) > 0 {
		b.WriteString("Specs already in this project, for their style and names:\n")
		for _, ex := range examples[:min(len(examples), maxExamples)] {
			fmt.Fprintf(&b, "---\n%s\n", strings.TrimSpace(ex))
		}
		b.WriteString("---\n\n")
	}
	b.WriteString("Description:\n" + strings.TrimSpace(description))
	return b.String()
}

// repairPrompt asks again, quoting the answer that failed and why.
func repairPrompt(user, answer string, err error) string {
	return user + "\n\nYour previous answer was:\n" + answer + "\n\nIt is invalid: " + err.Error() +
		"\nAnswer again with only the corrected JSON object."
}
