package bootstrap

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const gitHooksDir = ".githooks"

// gitHook is a tracked git hook with a block Dendrite manages; the rest of the script is the user's.
type gitHook struct {
	name, begin, end string
	// commands is the body of the block, advice what to add by hand where git uses another hooks path.
	commands, advice string
}

func (h gitHook) path() string  { return gitHooksDir + "/" + h.name }
func (h gitHook) block() string { return h.begin + "\n" + h.commands + h.end + "\n" }

var (
	// preCommitHook applies the ticket lock to staged paths, so an agent that does not go through Claude Code
	// (AGY, Copilot, a script) cannot get around it by committing. It fails closed: with no dendrite on PATH the
	// commit is refused. `git commit --no-verify` remains the human's deliberate escape hatch.
	preCommitHook = gitHook{
		name:   "pre-commit",
		begin:  "# >>> dendrite managed: ticket lock >>>",
		end:    "# <<< dendrite managed: ticket lock <<<",
		advice: "dendrite hook pre-commit || exit 1",
		commands: "if command -v dendrite >/dev/null 2>&1; then\n" +
			"  dendrite hook pre-commit || exit 1\n" +
			"else\n" +
			"  echo \"blocked: dendrite is not on PATH, so this commit cannot be checked against a ticket claim\" >&2\n" +
			"  exit 1\n" +
			"fi\n",
	}
	// postMergeHook shows the merged UI components in Penpot. The merge is done by then, so it never fails.
	postMergeHook = gitHook{
		name:   "post-merge",
		begin:  "# >>> dendrite managed: penpot back-sync >>>",
		end:    "# <<< dendrite managed: penpot back-sync <<<",
		advice: "dendrite hook post-merge || true",
		commands: "if command -v dendrite >/dev/null 2>&1; then\n" +
			"  dendrite hook post-merge || true\n" +
			"fi\n",
	}
	gitHooks = []gitHook{preCommitHook, postMergeHook}
)

// merge returns the hook script with Dendrite's block in it: a new script when there is none, the
// block replaced in place when the script has one, and the block appended after the user's own commands
// otherwise. changed is false when the script already holds exactly this block.
func (h gitHook) merge(existing string) (merged string, changed bool) {
	if strings.TrimSpace(existing) == "" {
		return "#!/bin/sh\n" + h.block(), true
	}
	if begin := strings.Index(existing, h.begin); begin >= 0 {
		if end := strings.Index(existing[begin:], h.end); end >= 0 {
			stop := begin + end + len(h.end)
			stop += len(existing[stop:]) - len(strings.TrimPrefix(existing[stop:], "\n"))
			merged = existing[:begin] + h.block() + existing[stop:]
			return merged, merged != existing
		}
	}
	if !strings.HasSuffix(existing, "\n") {
		existing += "\n"
	}
	return existing + "\n" + h.block(), true
}

// install writes the hook into .githooks (executable, tracked) and points git at it when the repository
// has no hooks path of its own. A repository with a different core.hooksPath keeps it; the note says what to add
// there. Directories that are not git repositories are left alone.
func (h gitHook) install(root string, dryRun bool) (created, updated []string, note string, err error) {
	if _, statErr := os.Stat(filepath.Join(root, ".git")); statErr != nil {
		return nil, nil, "", nil
	}
	path := filepath.Join(root, filepath.FromSlash(h.path()))
	existing, _ := os.ReadFile(path)
	merged, changed := h.merge(string(existing))
	if !dryRun {
		if err := writeScript(path, merged, changed); err != nil {
			return nil, nil, "", err
		}
	}
	switch {
	case changed && len(existing) == 0:
		created = append(created, h.path())
	case changed:
		updated = append(updated, h.path())
	}
	note, err = h.activate(root, dryRun)
	return created, updated, note, err
}

// writeScript writes a changed hook script, and makes it executable in any case.
func writeScript(path, content string, changed bool) error {
	if changed {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			return err
		}
	}
	return os.Chmod(path, 0o755)
}

// activate points git at .githooks unless the repository has a hooks path; for another one the note says what to add.
func (h gitHook) activate(root string, dryRun bool) (note string, err error) {
	out, _ := exec.Command("git", "-C", root, "config", "--get", "core.hooksPath").Output()
	current := strings.TrimSpace(string(out))
	switch {
	case current == gitHooksDir, current == "" && dryRun:
		return "", nil
	case current != "":
		return fmt.Sprintf("core.hooksPath is %q, so git does not run %s here: add `%s` to %s/%s", current, h.path(), h.advice, current, h.name), nil
	}
	if err := exec.Command("git", "-C", root, "config", "core.hooksPath", gitHooksDir).Run(); err != nil {
		return "", fmt.Errorf("set core.hooksPath: %w", err)
	}
	return "", nil
}
