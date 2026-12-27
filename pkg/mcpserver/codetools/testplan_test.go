package codetools_test

import (
	"encoding/json"
	"strings"
	"testing"

	"Dendrite/pkg/mcpserver/mcptest"
	"Dendrite/pkg/rag/ragtest"
	"Dendrite/pkg/testintel/bind"
)

func TestTestPlanToolPlansAndBinds(t *testing.T) {
	ragtest.UseStandin(t, "1.17.0")
	t.Setenv("LITELLM_PROXY_URL", "http://127.0.0.1:1")
	t.Setenv("DENDRITE_HOME", t.TempDir())
	t.Setenv("STANDIN_DEGRADED", "")
	srv := mcptest.NewDefaultServerForProfileTest()
	args, _ := json.Marshal(map[string]interface{}{
		"description":  "Given a user, when they log in, then they see the dashboard",
		"project_path": t.TempDir(), "lang": "ts", "offline": true, "no_local": true,
	})
	text, isErr := mcptest.CallTool(t, srv, "dendrite_test_plan", string(args))
	if isErr {
		t.Fatalf("tool error: %s", text)
	}
	var r bind.PlanResult
	if err := json.Unmarshal([]byte(text), &r); err != nil {
		t.Fatalf("not a plan: %v\n%s", err, text)
	}
	if len(r.Binding.Bindings) != 3 || r.Binding.Bindings[1].Decision != bind.Reuse {
		t.Errorf("plan = %+v", r.Binding)
	}
}

func TestTestPlanToolReportsAnEmptyDescription(t *testing.T) {
	t.Setenv("LITELLM_PROXY_URL", "http://127.0.0.1:1")
	text, isErr := mcptest.CallTool(t, mcptest.NewDefaultServerForProfileTest(), "dendrite_test_plan", `{"description":" ","offline":true,"no_local":true}`)
	if !isErr || !strings.Contains(text, "the description is empty") {
		t.Errorf("want a tool error, got %v: %s", isErr, text)
	}
}
