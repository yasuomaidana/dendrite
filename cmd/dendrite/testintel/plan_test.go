package testintel

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/cmd/dendrite/internal/clitest"
	"Dendrite/pkg/rag/ragtest"
	"Dendrite/pkg/sidecar"
	"Dendrite/pkg/testintel/bind"
	"Dendrite/pkg/testintel/models"
	"Dendrite/pkg/testkit"

	"github.com/spf13/cobra"
)

var planOutput = clitest.Output(func() *cobra.Command { return NewPlanCmd() })

const gherkin = "Given a user, when they log in, then they see the dashboard"

// planEnv runs Stage 1 without models and Stage 2 against the stand-in sidecar; degraded sets its flag.
func planEnv(t *testing.T, degraded string) {
	t.Helper()
	ragtest.UseStandin(t, "1.17.0") // builds with go, before isolate empties PATH
	bin := os.Getenv(sidecar.EnvVar(models.SidecarBinary))
	isolate(t, false)
	t.Setenv(sidecar.EnvVar(models.SidecarBinary), bin)
	t.Setenv("STANDIN_DEGRADED", degraded)
	t.Setenv("STANDIN_LOG", "")
}

func TestPlanTable(t *testing.T) {
	planEnv(t, "1")
	out, code := planOutput(t, "plan", "--offline", "--no-local", "--lang", "go", "--root", t.TempDir(), gherkin)
	testkit.Equal(t, "exit", code, 0)
	testkit.Contains(t, squeeze(out),
		"when they log in REUSE loginAs (e2e/helpers/auth, e2e/helpers/auth.ts:4) 0.90",
		"then they see the dashboard they see the dashboard CREATE_NEW new Go t.Helper() function theySeeTheDashboard in internal/testkit/testkit.go 0.00",
		"steps by rule-splitter (degraded); reuse rate 33%",
		"DEGRADED (generate): the rule-based splitter wrote the steps",
		"DEGRADED (bind): the sidecar ranked without vectors or without a reranker")
}

func TestPlanJSON(t *testing.T) {
	planEnv(t, "")
	t.Cleanup(func() { cli.Globals.JSON = false })
	out, code := planOutput(t, "plan", "--offline", "--no-local", "--json", "--root", t.TempDir(), gherkin)
	testkit.Equal(t, "exit", code, 0)
	var r bind.PlanResult
	testkit.Check(t, json.Unmarshal([]byte(out), &r))
	testkit.Equal(t, "bindings", len(r.Binding.Bindings), 3)
	testkit.Equal(t, "bind not degraded", r.Binding.Degraded, false)
	testkit.NotContains(t, out, "DEGRADED")
}

func TestPlanErrors(t *testing.T) {
	planEnv(t, "")
	clitest.UsageErrors(planOutput)(t, [][]string{{"plan"}, {"plan", "a", "b"}})
	out, code := planOutput(t, "plan", "--offline", "--no-local", " ")
	testkit.Contains(t, out, "the description is empty")
	if code == 0 {
		t.Error("an empty description must fail")
	}
	if runPlan(context.Background(), brokenWriter{}, gherkin, offlinePlan(t)) == nil {
		t.Error("a failed write must be reported")
	}
}

func offlinePlan(t *testing.T) bind.PlanOptions {
	t.Helper()
	var o bind.PlanOptions
	o.Decompose.Models.Offline, o.Decompose.Models.NoLocal = true, true
	o.Bind.Root = t.TempDir()
	return o
}
