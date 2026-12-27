package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"Dendrite/pkg/fsutil/fsutiltest"
)

// ghRecorder is a local `gh` that writes down its arguments and knows a release only when $RELEASES names it.
const ghRecorder = `#!/bin/sh
echo "$*" >> "$GH_LOG"
[ "$1 $2" != "release view" ] || [ "$3" = "$RELEASES" ]
`

// publish runs scripts/publish-release.sh and returns the gh calls it made, the notes and the output.
func publish(t *testing.T, tag, existing, changelog string) (calls, notes, output string, err error) {
	t.Helper()
	script, absErr := filepath.Abs("../../../../scripts/publish-release.sh")
	if absErr != nil {
		t.Fatal(absErr)
	}
	dir := t.TempDir()
	fsutiltest.WriteFile(t, dir, "CHANGELOG.md", changelog)
	fsutiltest.WriteFile(t, dir, "dist/dendrite_linux_amd64", "binary")
	fsutiltest.WriteFile(t, dir, "dist/dendrite_linux_amd64.sha256", "digest")
	fsutiltest.WriteFile(t, dir, "bin/gh", ghRecorder)
	if err := os.Chmod(filepath.Join(dir, "bin", "gh"), 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "gh.log")
	cmd := exec.Command("bash", script, tag)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"), "GH_LOG="+log, "RELEASES="+existing)
	out, err := cmd.CombinedOutput()
	read := func(path string) string {
		data, readErr := os.ReadFile(path)
		if readErr != nil && !os.IsNotExist(readErr) {
			t.Fatal(readErr)
		}
		return string(data)
	}
	return read(log), read(filepath.Join(dir, "notes.md")), string(out), err
}

const sampleChangelog = "# Changelog\n\n## [Unreleased]\n\n- later\n\n## [1.2.3] - 2026-01-01\n\n- this one\n\n## [1.2.2] - 2025-01-01\n\n- before\n"

func TestPublishReleaseCreatesAMissingReleaseAndFillsAnExistingOne(t *testing.T) {
	const files = "dist/dendrite_linux_amd64 dist/dendrite_linux_amd64.sha256"
	cases := map[string]struct{ existing, want string }{
		"missing": {"", "release view v1.2.3\nrelease create v1.2.3 " + files + " --title Dendrite v1.2.3 --notes-file notes.md\n"},
		"existing": {"v1.2.3", "release view v1.2.3\nrelease upload v1.2.3 " + files + " --clobber\n" +
			"release edit v1.2.3 --title Dendrite v1.2.3 --notes-file notes.md\n"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			calls, notes, out, err := publish(t, "v1.2.3", c.existing, sampleChangelog)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if calls != c.want {
				t.Errorf("gh calls:\n%swant:\n%s", calls, c.want)
			}
			if strings.TrimSpace(notes) != "- this one" {
				t.Errorf("the notes are the section of this version only, got %q", notes)
			}
		})
	}
}

func TestPublishReleaseStopsWithoutAChangelogSection(t *testing.T) {
	calls, _, out, err := publish(t, "v9.9.9", "", sampleChangelog)
	if err == nil || calls != "" || !strings.Contains(out, "no [9.9.9] section") {
		t.Fatalf("err=%v calls=%q output=%q", err, calls, out)
	}
}

func TestTheChangelogDescribesThisVersion(t *testing.T) {
	changelog, err := os.ReadFile("../../../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, out, err := publish(t, "v"+Version, "", string(changelog)); err != nil {
		t.Fatalf("the Release workflow would refuse v%s: %v\n%s", Version, err, out)
	}
}

func TestReleaseWorkflowPublishesWithTheScript(t *testing.T) {
	workflow, err := os.ReadFile("../../../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(workflow), `run: bash scripts/publish-release.sh "$GITHUB_REF_NAME"`) {
		t.Error("release.yml does not run scripts/publish-release.sh")
	}
}
