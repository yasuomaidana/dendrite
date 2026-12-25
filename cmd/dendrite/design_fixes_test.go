package main

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ui/penpot/penpottest"
	"Dendrite/pkg/ui/penpot/rpc"
	"Dendrite/pkg/ui/penpot/setup"
)

// command finds each dendrite command in a text, up to its first argument.
var command = regexp.MustCompile(`dendrite((?: [a-z][a-z-]*)+)`)

// commandsIn checks that every command that text tells the user to run exists, and returns how many it names.
func commandsIn(t *testing.T, text string) int {
	t.Helper()
	found := command.FindAllStringSubmatch(text, -1)
	for _, m := range found {
		cmd, _, err := newRootCmd().Find(strings.Fields(m[1]))
		if err != nil || !cmd.Runnable() || cmd.HasSubCommands() {
			t.Errorf("%q names no command that can be run: %v", m[0], err)
		}
	}
	return len(found)
}

// The doctor's fixes are run as they are printed.
func TestTheFixesOfTheDesignDoctorAreCommands(t *testing.T) {
	srv := penpottest.Serve()
	defer srv.Close()
	t.Setenv("DENDRITE_STATE_DIR", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	o := setup.Options{Root: t.TempDir(), Canvas: "http://127.0.0.1:1/mcp", Timeout: 5 * time.Second}
	commands := 0
	for _, env := range [][2]string{{srv.URL, ""}, {srv.URL, "wrong-token"}, {srv.URL, penpottest.Token}, {"http://127.0.0.1:1", penpottest.Token}} {
		t.Setenv(rpc.BaseURLEnv, env[0])
		t.Setenv(rpc.TokenEnv, env[1])
		for _, c := range setup.Doctor(t.Context(), o).Checks {
			commands += commandsIn(t, c.Fix)
		}
	}
	testkit.Equal(t, "the fixes name commands", commands > 10, true)
}
