package bootstrap

import (
	"Dendrite/pkg/testkit"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitRepoAt(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	gitRun(t, root, "init", "-q")
	return root
}

func gitRun(t *testing.T, root string, args ...string) string { return testkit.Git(t, root, args...) }

func TestMergeManagedBlock(t *testing.T) {
	const user = "#!/bin/sh\necho lint\nexit_code=0"
	h := preCommitHook
	fresh := "#!/bin/sh\n" + h.block()
	testkit.Contains(t, h.block(), "dendrite hook pre-commit || exit 1")
	for name, c := range map[string]struct{ existing, want string }{
		"no script yet":                      {"", fresh},
		"the block is there already":         {fresh, fresh},
		"the user's commands stay first":     {user, user + "\n\n" + h.block()},
		"a stale block is replaced in place": {"#!/bin/sh\necho before\n" + h.begin + "\nold content\n" + h.end + "\necho after\n", "#!/bin/sh\necho before\n" + h.block() + "echo after\n"},
		"a block with no end is not trusted": {"#!/bin/sh\n" + h.begin + "\nno end marker\n", "#!/bin/sh\n" + h.begin + "\nno end marker\n\n" + h.block()},
	} {
		got, changed := h.merge(c.existing)
		testkit.Equal(t, name, got, c.want)
		testkit.Equal(t, name+": changed", changed, c.want != c.existing)
	}
}

// installed installs the pre-commit hook and says what that did.
func installed(t *testing.T, root string) (outcome, note string) {
	t.Helper()
	created, updated, note, err := preCommitHook.install(root, false)
	testkit.Check(t, err)
	return fmt.Sprintf("created %v updated %v", created, updated), note
}

func TestInstallGitHookInAFreshRepository(t *testing.T) {
	root := gitRepoAt(t)
	for _, want := range []string{"created [.githooks/pre-commit] updated []", "created [] updated []"} {
		outcome, note := installed(t, root)
		testkit.Equal(t, "outcome", outcome, want)
		testkit.Equal(t, "note", note, "")
	}
	info, err := os.Stat(filepath.Join(root, preCommitHook.path()))
	if err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Errorf("the hook must be executable: %v, %v", info, err)
	}
	testkit.Equal(t, "core.hooksPath", gitRun(t, root, "config", "--get", "core.hooksPath"), gitHooksDir)
}

func TestInstallGitHookKeepsTheUsersHook(t *testing.T) {
	const own = "#!/bin/sh\necho my own check\n"
	root := gitRepoAt(t)
	path := filepath.Join(root, preCommitHook.path())
	testkit.WriteFile(t, path, own, 0o755)
	outcome, _ := installed(t, root)
	testkit.Equal(t, "outcome", outcome, "created [] updated [.githooks/pre-commit]")
	if data, _ := os.ReadFile(path); !strings.HasPrefix(string(data), own) {
		t.Errorf("the user's own hook was disturbed:\n%s", data)
	}
}

func TestInstallGitHookKeepsTheHooksPathOfTheRepository(t *testing.T) {
	other := gitRepoAt(t)
	gitRun(t, other, "config", "core.hooksPath", "tools/hooks")
	_, note := installed(t, other)
	testkit.Contains(t, note, `core.hooksPath is "tools/hooks"`, "add `dendrite hook pre-commit || exit 1` to tools/hooks/pre-commit")
	testkit.Equal(t, "core.hooksPath", gitRun(t, other, "config", "--get", "core.hooksPath"), "tools/hooks")

	preset := gitRepoAt(t)
	gitRun(t, preset, "config", "core.hooksPath", gitHooksDir)
	_, note = installed(t, preset)
	testkit.Equal(t, "note", note, "")
}

func TestInstallGitHookSkipsNonRepositoriesAndDryRuns(t *testing.T) {
	plain := t.TempDir()
	if c, u, n, err := preCommitHook.install(plain, false); err != nil || len(c)+len(u) != 0 || n != "" {
		t.Errorf("not a git repository: %v %v %q %v", c, u, n, err)
	}
	if _, err := os.Stat(filepath.Join(plain, gitHooksDir)); err == nil {
		t.Error("nothing may be written outside a git repository")
	}

	root := gitRepoAt(t)
	created, _, _, err := preCommitHook.install(root, true)
	if err != nil || len(created) != 1 {
		t.Errorf("a dry run reports what it would create: %v %v", created, err)
	}
	if _, err := os.Stat(filepath.Join(root, preCommitHook.path())); err == nil {
		t.Error("a dry run wrote the hook")
	}
	if out, _ := exec.Command("git", "-C", root, "config", "--get", "core.hooksPath").Output(); strings.TrimSpace(string(out)) != "" {
		t.Error("a dry run changed core.hooksPath")
	}
}

func TestInstallGitHookReportsWhatItCannotWrite(t *testing.T) {
	root := gitRepoAt(t)
	if err := os.WriteFile(filepath.Join(root, gitHooksDir), []byte("a file where the directory belongs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := preCommitHook.install(root, false); err == nil {
		t.Error("a hooks directory that cannot be created is an error")
	}

	// git replaces .git/config through a lock file, so it is the directory that must not be writable.
	locked := gitRepoAt(t)
	gitDir := filepath.Join(locked, ".git")
	if err := os.Chmod(gitDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(gitDir, 0o755) })
	probe := filepath.Join(gitDir, "probe")
	canWrite := os.WriteFile(probe, nil, 0o644) == nil // root ignores permissions
	_ = os.Remove(probe)
	_, _, _, err := preCommitHook.install(locked, false)
	failed := err != nil && strings.Contains(err.Error(), "core.hooksPath")
	if canWrite == failed {
		t.Errorf("writable = %v but err = %v", canWrite, err)
	}
}

// path with a stand-in dendrite first, followed by the system's.
func withDendrite(t *testing.T, body string) []string {
	t.Helper()
	dir := t.TempDir()
	if body != "" {
		if err := os.WriteFile(filepath.Join(dir, "dendrite"), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	path := dir + string(os.PathListSeparator) + "/usr/bin:/bin"
	return append(os.Environ(), "PATH="+path)
}

func TestTheInstalledHookRefusesAndAllowsLikeTheLock(t *testing.T) {
	root := gitRepoAt(t)
	if _, _, _, err := preCommitHook.install(root, false); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(root, preCommitHook.path())
	run := func(body string) (int, string) {
		cmd := exec.Command("/bin/sh", script)
		cmd.Env = withDendrite(t, body)
		out, err := cmd.CombinedOutput()
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode(), string(out)
		}
		return 0, string(out)
	}
	if code, _ := run("exit 0"); code != 0 {
		t.Errorf("lock allows: exit %d", code)
	}
	if code, out := run(`echo "blocked: no Dendrite session/ticket claim" >&2; exit 2`); code != 1 || !strings.Contains(out, "no Dendrite session/ticket claim") {
		t.Errorf("lock refuses: exit %d, %q", code, out)
	}
	if code, out := run(""); code != 1 || !strings.Contains(out, "dendrite is not on PATH") {
		t.Errorf("no dendrite: exit %d, %q (the hook fails closed)", code, out)
	}
}

func TestGitHonoursTheInstalledHook(t *testing.T) {
	root := gitRepoAt(t)
	if _, _, _, err := preCommitHook.install(root, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "add", "a.txt")

	commit := func(body string, extra ...string) error {
		args := append([]string{"-C", root, "commit", "-q", "-m", "work"}, extra...)
		cmd := exec.Command("git", args...)
		cmd.Env = append(withDendrite(t, body), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Logf("git commit: %s", out)
		}
		return err
	}
	if err := commit("exit 2"); err == nil {
		t.Fatal("git committed although the lock refused")
	}
	if err := commit("exit 2", "--no-verify"); err != nil {
		t.Errorf("--no-verify is the human's escape hatch: %v", err)
	}
	gitRun(t, root, "reset", "-q", "--soft", "HEAD~0")
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, root, "add", "b.txt")
	if err := commit("exit 0"); err != nil {
		t.Errorf("git refused although the lock allowed: %v", err)
	}
}

// The post-merge hook runs after the merge is done: whatever dendrite answers, or without it, git merge succeeds.
func TestGitMergeSucceedsWhateverThePostMergeHookDoes(t *testing.T) {
	root := t.TempDir()
	testkit.GitInit(t, root, "main")
	created, _, note, err := postMergeHook.install(root, false)
	if err != nil || note != "" || len(created) != 1 || created[0] != ".githooks/post-merge" {
		t.Fatalf("created=%v note=%q err=%v", created, note, err)
	}
	identity := []string{"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com"}
	git := func(body string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(withDendrite(t, body), identity...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("", "commit", "-q", "--allow-empty", "-m", "base")
	for branch, body := range map[string]string{"works": `echo "ran $*"`, "fails": `echo "ran $*"; exit 3`, "missing": ""} {
		git("", "checkout", "-q", "-b", branch)
		git("", "commit", "-q", "--allow-empty", "-m", branch)
		git("", "checkout", "-q", "main")
		out := git(body, "merge", "--no-ff", "-m", "merge "+branch, branch)
		if ran := strings.Contains(out, "ran hook post-merge"); ran != (body != "") {
			t.Errorf("%s: hook ran = %v\n%s", branch, ran, out)
		}
	}
}
