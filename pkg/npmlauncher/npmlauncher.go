// Package npmlauncher runs programs that are published on npm, such as Playwright, with the launcher that the user
// chose: Bun (bunx) or npx. The choice, its default and the advice for a missing launcher are those of
// dendrite-mcp-hub, so everything that Dendrite starts follows the same rule.
package npmlauncher

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"

	"github.com/yasuomaidana/dendrite-mcp-hub/pkg/testhub"
)

// Env is the user's setting: "bun", "npx", or nothing for Bun when it is installed and otherwise npx. It belongs in
// $DENDRITE_HOME/.env, because which launcher is installed depends on the machine and not on the project.
const Env = "DENDRITE_NPM_LAUNCHER"

// Playwright is the pinned Playwright MCP server, started by the user's launcher. A launcher that is unknown or not
// installed is its Problem; the other one is never used instead.
func Playwright(o testhub.PlaywrightOptions) testhub.Child {
	setting := os.Getenv(Env)
	o.Launcher = testhub.Launcher(setting) // PlaywrightChild reads it with ParseLauncher
	child := testhub.PlaywrightChild(o)
	if child.Problem != "" && setting != "" {
		child.Problem = Env + ": " + child.Problem
	}
	return child
}

// Command is the user's launcher with args, which start with a package or a program of the project. Both launchers
// take the program from the project when it is there and download it, without a question, when it is not.
func Command(ctx context.Context, args ...string) (*exec.Cmd, error) {
	child := Playwright(testhub.PlaywrightOptions{})
	if child.Problem != "" {
		return nil, errors.New(child.Problem)
	}
	pkg := slices.Index(child.Args, testhub.PlaywrightMCP.Package+"@"+testhub.PlaywrightMCP.Version)
	return exec.CommandContext(ctx, child.Command, slices.Concat(child.Args[:pkg], args)...), nil
}
