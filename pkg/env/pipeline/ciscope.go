package pipeline

import (
	_ "embed"

	"Dendrite/pkg/directive"
)

// CIScopeScriptPath is the script that decides whether a pull request needs the heavy steps, relative to the
// project root.
const CIScopeScriptPath = "scripts/ci-scope.sh"

// scopeIf gates a step on the answer of the scope step: it is false only for a pull request that changes
// documentation alone.
const scopeIf = "steps.scope.outputs.code == 'true'"

// scopeStep follows the checkout of every job that builds. The job still starts and reports, so a required check
// is never left waiting; its later steps carry scopeIf and are skipped for a documentation-only pull request.
const scopeStep = "      - name: Scope (documentation-only changes skip the heavy steps)\n" +
	"        id: scope\n        shell: bash\n        env:\n          BASE_SHA: ${{ github.event.pull_request.base.sha }}\n" +
	"        run: sh " + CIScopeScriptPath + "\n"

// ciScopeScript answers code=false only for a pull request whose files are all Markdown or licence files, none
// deleted or renamed. Everything else, a push, a schedule, a doubt, answers code=true.
//
//go:embed ciscope.sh
var ciScopeScript []byte

func init() {
	directive.Register(directive.Artifact{Path: CIScopeScriptPath, Content: ciScopeContent, Owns: ownsDBAccess})
}

// ciScopeContent writes the script for a project that has a component, since only those get a workflow.
func ciScopeContent(dir string, _ directive.Set) []byte {
	if comps, _ := Detect(dir); len(comps) == 0 {
		return nil
	}
	return ciScopeScript
}

// gate adds the scope condition to the steps an extension injects, keeping any condition they already have.
func gate(steps []map[string]any) []map[string]any {
	out := make([]map[string]any, len(steps))
	for i, s := range steps {
		cp := make(map[string]any, len(s)+1)
		for k, v := range s {
			cp[k] = v
		}
		if own, ok := cp["if"].(string); ok && own != "" {
			cp["if"] = scopeIf + " && (" + own + ")"
		} else {
			cp["if"] = scopeIf
		}
		out[i] = cp
	}
	return out
}
