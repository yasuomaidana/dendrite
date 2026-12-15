package pipeline

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"Dendrite/pkg/directive"
	"Dendrite/pkg/fsutil/fsutiltest"
)

// stepsOf returns the steps of every job of a rendered workflow, by job id.
func stepsOf(t *testing.T, text string) map[string][]map[string]any {
	t.Helper()
	var wf struct {
		Jobs map[string]struct {
			Steps []map[string]any `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(text), &wf); err != nil {
		t.Fatalf("workflow is not YAML: %v", err)
	}
	out := map[string][]map[string]any{}
	for id, j := range wf.Jobs {
		out[id] = j.Steps
	}
	return out
}

func TestHeavyJobsSkipTheirStepsForDocumentationAndGuardJobsDoNot(t *testing.T) {
	root := t.TempDir()
	fsutiltest.WriteFile(t, root, "go.mod", "module x\n")
	fsutiltest.WriteFile(t, root, "Cargo.toml", "[workspace]\n")
	ext := Extension{PreTest: []map[string]any{{"name": "sidecar", "run": "make sidecar"}, {"name": "svc", "if": "github.ref == 'x'", "run": "up"}}}
	text, _ := render(t, root, directive.Defaults(), ext)
	jobs := stepsOf(t, text)
	for _, id := range []string{"quality", "go", "rust"} {
		steps := jobs[id]
		if len(steps) < 3 || steps[0]["uses"] == nil || steps[1]["id"] != "scope" || steps[1]["run"] != "sh scripts/ci-scope.sh" {
			t.Fatalf("job %s: checkout, then the scope step:\n%s", id, text)
		}
		for _, s := range steps[2:] {
			cond, _ := s["if"].(string)
			if !strings.HasPrefix(cond, scopeIf) {
				t.Errorf("job %s: step %v is not gated on the scope (if=%q)", id, s["name"], cond)
			}
		}
	}
	for _, id := range []string{"release-refs", "db-access"} {
		for _, s := range jobs[id] {
			if s["id"] == "scope" || s["if"] != nil {
				t.Errorf("guard job %s must always run in full, step %v", id, s["name"])
			}
		}
	}
	if !strings.Contains(text, "if: steps.scope.outputs.code == 'true' && (github.ref == 'x')") {
		t.Errorf("an extension step keeps its own condition next to the scope:\n%s", text)
	}
}

func TestOnlyProjectsWithAComponentGetTheScopeScript(t *testing.T) {
	with, without := t.TempDir(), t.TempDir()
	fsutiltest.WriteFile(t, with, "go.mod", "module x\n")
	fsutiltest.WriteFile(t, without, "README.md", "x")
	if got := ciScopeContent(with, directive.Defaults()); len(got) == 0 || !ownsDBAccess(got) {
		t.Error("a project with a component gets the managed script")
	}
	if ciScopeContent(without, directive.Defaults()) != nil {
		t.Error("a project with no component gets none")
	}
}

// scopeCase runs scripts/ci-scope.sh against a throwaway pull request: a base commit, then the change.
func scopeCase(t *testing.T, event string, change func(dir string)) string {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	for p, c := range map[string]string{"src/lib.rs": "a", "README.md": "a", "CHANGELOG.md": "a", "docs/a.md": "a"} {
		fsutiltest.WriteFile(t, dir, p, c)
	}
	git("add", "-A")
	git("commit", "-qm", "base")
	base := git("rev-parse", "HEAD")
	// the script fetches the base from origin, so origin is the repository itself
	git("remote", "add", "origin", dir)
	change(dir)
	git("add", "-A")
	git("commit", "-qm", "change")
	script := filepath.Join(dir, "ci-scope.sh")
	if err := os.WriteFile(script, ciScopeScript, 0o755); err != nil {
		t.Fatal(err)
	}
	outFile := filepath.Join(t.TempDir(), "out")
	cmd := exec.Command("sh", script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GITHUB_EVENT_NAME="+event, "BASE_SHA="+base, "GITHUB_OUTPUT="+outFile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("script: %v\n%s", err, out)
	}
	got, _ := os.ReadFile(outFile)
	return strings.TrimSpace(string(got))
}

func TestTheScopeScriptSkipsOnlyPullRequestsThatChangeDocumentation(t *testing.T) {
	write := func(p, c string) func(string) {
		return func(d string) { fsutiltest.WriteFile(t, d, p, c) }
	}
	remove := func(p string) func(string) { return func(d string) { _ = os.Remove(filepath.Join(d, p)) } }
	rename := func(from, to string) func(string) {
		return func(d string) { _ = os.Rename(filepath.Join(d, from), filepath.Join(d, to)) }
	}
	two := func(a, b func(string)) func(string) { return func(d string) { a(d); b(d) } }
	cases := []struct {
		name, event, want string
		change            func(string)
	}{
		{"markdown only", "pull_request", "code=false", two(write("README.md", "b"), write("docs/a.md", "b"))},
		{"new markdown file", "pull_request", "code=false", write("docs/new.md", "n")},
		{"licence file", "pull_request", "code=false", write("LICENSE-MIT", "l")},
		{"source change", "pull_request", "code=true", write("src/lib.rs", "b")},
		{"markdown plus source", "pull_request", "code=true", two(write("README.md", "b"), write("src/lib.rs", "b"))},
		{"workflow change", "pull_request", "code=true", write(".github/workflows/ci.yml", "x")},
		{"deleted changelog", "pull_request", "code=true", remove("CHANGELOG.md")},
		{"renamed markdown", "pull_request", "code=true", rename("docs/a.md", "docs/b.md")},
		{"push is never skipped", "push", "code=true", write("README.md", "b")},
		{"schedule is never skipped", "schedule", "code=true", write("README.md", "b")},
		{"manual run is never skipped", "workflow_dispatch", "code=true", write("README.md", "b")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := scopeCase(t, c.event, c.change); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
