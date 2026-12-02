package codetools

import (
	"context"

	. "Dendrite/pkg/mcpserver"
	"Dendrite/pkg/testintel/bind"
	"Dendrite/pkg/testintel/decompose"
	"Dendrite/pkg/testintel/models"
)

// TODO(move:dendrite-mcp-hub,DMCP-1): moves with the code tools once the hub defines their ports.

// registerTestPlanTool registers dendrite_test_plan, the MCP face of `dendrite test plan` (DEN-956).
func registerTestPlanTool(s *Server, _ Dependencies) {
	s.RegisterTool(Tool{
		Name: "dendrite_test_plan",
		Description: "Plan a test before writing it: break a description into typed steps (given/when/then) and bind each " +
			"step to a test helper the project already has (REUSE, with its import and file:line) or propose a new one " +
			"(CREATE_NEW, with kind, name and path). Reuse the REUSE helpers; write helpers only for CREATE_NEW",
		InputSchema: ObjectSchema([]string{"description"}, testPlanProps()),
	}, testPlanHandler)
}

// testPlanProps are the tool's arguments: name, JSON type and description.
func testPlanProps() map[string]interface{} {
	props := map[string]interface{}{}
	for _, p := range [][3]string{
		{"description", "string", "What the test should do, in plain words or Gherkin"},
		{"project_path", "string", "Project whose test helpers are searched (default: '.')"},
		{"lang", "string", "Language of new helpers: go, rust or ts (default: ts)"},
		{"offline", "boolean", "Never use paid gateway models"},
		{"no_local", "boolean", "Skip local models"},
	} {
		props[p[0]] = TypedProp(p[1], p[2])
	}
	return props
}

func testPlanHandler(ctx context.Context, args map[string]interface{}) (*CallToolResult, error) {
	result, err := bind.Plan(ctx, StringArgOr(args, "description", ""), bind.PlanOptions{
		Decompose: decomposeOptions(BoolArgOr(args, "offline", false), BoolArgOr(args, "no_local", false)),
		Bind:      bind.Options{Root: StringArgOr(args, "project_path", "."), Lang: StringArgOr(args, "lang", ""), Cache: bind.DefaultCache()},
	})
	if err != nil {
		return ErrorResult("test plan failed: %v", err), nil
	}
	return TextResult(string(IndentJSON(result))), nil
}

// decomposeOptions narrows the model ladder of Stage 1.
func decomposeOptions(offline, noLocal bool) decompose.Options {
	return decompose.Options{Models: models.Options{Offline: offline, NoLocal: noLocal}}
}
