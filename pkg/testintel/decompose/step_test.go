package decompose

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		answer  string
		steps   int
		problem string // "" when valid
	}{
		{"valid", good, 2, ""},
		{"not JSON", "steps: none", 0, "not a steps object"},
		{"unknown field", `{"steps":[],"notes":"x"}`, 0, "not a steps object"},
		{"no steps", `{"steps":[]}`, 0, "steps is empty"},
		{"every field wrong", `{"steps":[{"keyword":"maybe","action":" ","target":{"kind":"page","name":""},"expected_assertion":"","confidence":"sure"}]}`,
			0, `steps[0]: keyword "maybe" is not one of [given when then]; steps[0]: action is empty; steps[0]: target.kind "page" is not one of [ui http db cli fixture other]; steps[0]: target.name is empty; steps[0]: confidence "sure" is not high or low`},
		{"low confidence is allowed", `{"steps":[{"keyword":"when","action":"run","target":{"kind":"cli","name":"dendrite"},"expected_assertion":"","confidence":"low"}]}`, 1, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			steps, err := Validate(tt.answer)
			if tt.problem == "" {
				if err != nil || len(steps) != tt.steps {
					t.Errorf("Validate = %d steps, %v; want %d steps", len(steps), err, tt.steps)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.problem) || steps != nil {
				t.Errorf("Validate error = %v, want it to contain %q", err, tt.problem)
			}
		})
	}
}

// The schema sent to the model and the validator agree on the fields and their enums.
func TestSchemaMatchesTheValidator(t *testing.T) {
	var schema struct {
		Properties struct {
			Steps struct {
				Items struct {
					Required   []string `json:"required"`
					Properties struct {
						Keyword    struct{ Enum []string } `json:"keyword"`
						Confidence struct{ Enum []string } `json:"confidence"`
						Target     struct {
							Properties struct {
								Kind struct{ Enum []string } `json:"kind"`
							} `json:"properties"`
						} `json:"target"`
					} `json:"properties"`
				} `json:"items"`
			} `json:"steps"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(Schema, &schema); err != nil {
		t.Fatal(err)
	}
	item := schema.Properties.Steps.Items
	checks := map[string][2][]string{
		"required":    {item.Required, {"keyword", "action", "target", "expected_assertion"}},
		"keyword":     {item.Properties.Keyword.Enum, keywords},
		"target.kind": {item.Properties.Target.Properties.Kind.Enum, targetKinds},
		"confidence":  {append([]string{""}, item.Properties.Confidence.Enum...), confidences},
	}
	for field, c := range checks {
		if !reflect.DeepEqual(c[0], c[1]) {
			t.Errorf("%s: schema %v, validator %v", field, c[0], c[1])
		}
	}
}
