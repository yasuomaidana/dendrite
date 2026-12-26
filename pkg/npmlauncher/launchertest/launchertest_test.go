package launchertest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"Dendrite/pkg/npmlauncher"
	"Dendrite/pkg/testkit"
)

func TestInstallReplacesBothPrograms(t *testing.T) {
	t.Setenv(npmlauncher.Env, "npx")
	dir := Install(t, "#!/bin/sh\necho \"${0##*/} $*\"\n")
	testkit.Equal(t, "setting", os.Getenv(npmlauncher.Env), "")
	for _, program := range Programs {
		testkit.Equal(t, program, testkit.Build(t, func() (string, error) { return exec.LookPath(program) }), filepath.Join(dir, program))
		out := testkit.Build(t, func() ([]byte, error) { return exec.Command(program, "x").Output() })
		testkit.Equal(t, "output", string(out), program+" x\n")
	}
}

func TestOnlyLeavesOneProgramOrNone(t *testing.T) {
	for _, launcher := range []string{"bun", "npx", ""} {
		t.Setenv(npmlauncher.Env, "npx")
		Only(t, launcher)
		testkit.Equal(t, "setting", os.Getenv(npmlauncher.Env), "")
		for name, program := range Programs {
			_, err := exec.LookPath(program)
			testkit.Equal(t, program+" with only "+launcher, err == nil, name == launcher)
		}
	}
}
