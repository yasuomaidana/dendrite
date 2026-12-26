package npmlauncher_test

import (
	"os/exec"
	"strings"
	"testing"

	"Dendrite/pkg/npmlauncher"
	"Dendrite/pkg/npmlauncher/launchertest"
	"Dendrite/pkg/testkit"
)

const (
	bunLine = "bunx har-to-k6 in.har"
	npxLine = "npx -y har-to-k6 in.har"
)

func TestCommandFollowsTheSetting(t *testing.T) {
	launchertest.Install(t, "#!/bin/sh\n")
	for setting, want := range map[string]string{"bun": bunLine, "npx": npxLine, " Bun ": bunLine, "NPX": npxLine, "": bunLine} {
		t.Setenv(npmlauncher.Env, setting)
		cmd := testkit.Build(t, func() (*exec.Cmd, error) { return npmlauncher.Command(t.Context(), "har-to-k6", "in.har") })
		testkit.Equal(t, "setting "+setting, strings.Join(cmd.Args, " "), want)
	}
}

func TestCommandUsesWhatIsInstalledWithoutASetting(t *testing.T) {
	for only, want := range map[string]string{"bun": bunLine, "npx": npxLine} {
		launchertest.Only(t, only)
		cmd := testkit.Build(t, func() (*exec.Cmd, error) { return npmlauncher.Command(t.Context(), "har-to-k6", "in.har") })
		testkit.Equal(t, "only "+only, strings.Join(cmd.Args, " "), want)
	}
}

func TestCommandSaysWhatToDo(t *testing.T) {
	for _, tc := range []struct {
		name, installed, setting string
		want                     []string
	}{
		{"bun is missing", "npx", "bun", []string{npmlauncher.Env, `"bunx"`, "install Bun", `set the launcher to "npx"`}},
		{"npx is missing", "bun", "npx", []string{npmlauncher.Env, `"npx"`, "install Node.js", `set the launcher to "bun"`}},
		{"unknown", "bun", "yarn", []string{npmlauncher.Env, `"yarn" is unknown`, `"bun" or "npx"`}},
		{"nothing is installed", "", "", []string{"install Bun", "or Node.js"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			launchertest.Only(t, tc.installed)
			t.Setenv(npmlauncher.Env, tc.setting)
			cmd, err := npmlauncher.Command(t.Context(), "x")
			if err == nil {
				t.Fatalf("want an error, got %v", cmd.Args)
			}
			testkit.Contains(t, err.Error(), tc.want...)
		})
	}
}
