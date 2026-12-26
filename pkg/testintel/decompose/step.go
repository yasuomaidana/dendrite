// Package decompose is Stage 1 of Test Intelligence (DEN-951): it turns a test description into typed steps
// that follow step.schema.json. A model writes them through the fallback ladder (pkg/testintel/models), with
// schema-constrained output, a validator and one repair retry; with no model left, a rule-based splitter
// answers and marks every step low confidence.
package decompose

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"Dendrite/pkg/testintel/models"
)

// Schema is the JSON Schema every answer follows; it is also sent to the model as its response format.
//
//go:embed step.schema.json
var Schema json.RawMessage

// Keywords, target kinds and confidences the schema allows.
var (
	keywords    = []string{"given", "when", "then"}
	targetKinds = []string{"ui", "http", "db", "cli", "fixture", "other"}
	confidences = []string{"", "high", "low"}
)

// Target is what a step acts on.
type Target struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// Step is one typed step.
type Step struct {
	Keyword           string `json:"keyword"`
	Action            string `json:"action"`
	Target            Target `json:"target"`
	ExpectedAssertion string `json:"expected_assertion"`
	Confidence        string `json:"confidence,omitempty"`
}

// Result is the steps of a description and which rung wrote them.
type Result struct {
	Steps []Step `json:"steps"`
	models.Result
}

// Validate decodes a model's answer and checks it against the schema. Its error lists every problem, so a
// repair prompt can quote it.
func Validate(answer string) ([]Step, error) {
	dec := json.NewDecoder(bytes.NewReader([]byte(answer)))
	dec.DisallowUnknownFields()
	var doc struct {
		Steps []Step `json:"steps"`
	}
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("not a steps object: %w", err)
	}
	if len(doc.Steps) == 0 {
		return nil, errors.New("steps is empty")
	}
	var problems []string
	for i, s := range doc.Steps {
		problems = append(problems, stepProblems(i, s)...)
	}
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "; "))
	}
	return doc.Steps, nil
}

func stepProblems(i int, s Step) []string {
	checks := []struct {
		ok   bool
		what string
	}{
		{slices.Contains(keywords, s.Keyword), fmt.Sprintf("keyword %q is not one of %v", s.Keyword, keywords)},
		{strings.TrimSpace(s.Action) != "", "action is empty"},
		{slices.Contains(targetKinds, s.Target.Kind), fmt.Sprintf("target.kind %q is not one of %v", s.Target.Kind, targetKinds)},
		{strings.TrimSpace(s.Target.Name) != "", "target.name is empty"},
		{slices.Contains(confidences, s.Confidence), fmt.Sprintf("confidence %q is not high or low", s.Confidence)},
	}
	var out []string
	for _, c := range checks {
		if !c.ok {
			out = append(out, fmt.Sprintf("steps[%d]: %s", i, c.what))
		}
	}
	return out
}
