package skills

import (
	"testing"

	"Dendrite/pkg/testkit"
)

// The skill must work with a Dendrite that has no test helpers, and must not sell their matches as certain.
func TestTheDesignSkillNamesEachStepAndItsLimits(t *testing.T) {
	testkit.Contains(t, DesignText, "name: "+Design+"\n", "Managed by `dendrite soma prepare`",
		"dendrite cortex design doctor", "dendrite cortex design connect", "dendrite chronos design link", "dendrite chronos context",
		"dendrite test plan", "dendrite test run", "dendrite chronos design check", "When a command is missing", "npx --no-install playwright test",
		"dendrite test index", "--corpus test_helpers", "come with DEN-951",
		"A match is a suggestion", "0.083", "penpot_export_svg", "dendrite_upstream_status")
}
