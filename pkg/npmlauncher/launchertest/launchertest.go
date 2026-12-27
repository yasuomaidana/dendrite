// Package launchertest puts stand-ins for bunx and npx on the PATH of a test, so that it behaves the same on a machine
// with Bun, with Node.js, with both or with none, and never downloads or starts a real package.
package launchertest

import (
	"os"
	"path/filepath"

	"Dendrite/pkg/npmlauncher"
	"Dendrite/pkg/testkit"
)

// Programs are the programs that the launchers "bun" and "npx" run.
var Programs = map[string]string{"bun": "bunx", "npx": "npx"}

// Install writes script as both programs, puts them first on PATH and returns their directory. No launcher is chosen
// then, whatever the person who runs the test has set.
func Install(t testkit.EnvT, script string) string {
	t.Helper()
	dir := t.TempDir()
	for _, program := range Programs {
		testkit.WriteFile(t, filepath.Join(dir, program), script, 0o755)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(npmlauncher.Env, "")
	return dir
}

// Only makes the program of one launcher, or none for "", the only one on PATH, and chooses no launcher.
func Only(t testkit.EnvT, launcher string) {
	t.Helper()
	dir := t.TempDir()
	if launcher != "" {
		testkit.WriteFile(t, filepath.Join(dir, Programs[launcher]), "#!/bin/sh\n", 0o755)
	}
	t.Setenv("PATH", dir)
	t.Setenv(npmlauncher.Env, "")
}
