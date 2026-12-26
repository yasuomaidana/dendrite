package setup

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/directive"
	"Dendrite/pkg/env/bootstrap"
	"Dendrite/pkg/npmlauncher"
	"Dendrite/pkg/personalcontext/canvas"
	"Dendrite/pkg/rag"
	"Dendrite/pkg/sidecar"
	"Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/hubport"
	"Dendrite/pkg/ui/penpot/rpc"
)

const fixPrepare = "dendrite soma prepare"

// allProbes lists the checks; one that others need comes before them.
func allProbes() []probe {
	return []probe{
		{name: "service", run: service},
		{name: "token", needs: []string{"service"}, run: token},
		{name: "file", needs: []string{"service", "token"}, run: file},
		{name: "mcp tools", needs: []string{"service", "token"}, run: tools},
		{name: "agents", run: agents},
		{name: "hook", run: hook},
		{name: "interactive penpot", run: interactive},
		{name: "test commands", run: testCommands},
		{name: "browser tests", run: browserTests},
		{name: "load tests", run: program("k6", "install k6 (https://grafana.com/docs/k6/latest/set-up/install-k6)")},
		{name: coreclient.BinaryName, run: helper(coreclient.BinaryName, "reads the props of components")},
		{name: rag.SidecarBinary, run: helper(rag.SidecarBinary, "finds components and test helpers")},
	}
}

func service(ctx context.Context, _ Options) Check {
	if err := rpc.Ping(ctx); err != nil {
		return Check{Status: Failed, Detail: design.OneLine(err.Error()), Fix: fixService}
	}
	return Check{Status: OK, Detail: "Penpot answers"}
}

// token asks for the teams: Penpot answers get-profile for a wrong token too, as an anonymous user.
func token(ctx context.Context, _ Options) Check {
	client, err := rpc.NewFromEnv()
	if err != nil { // the token is missing, whatever the service does
		c := unread(err)
		c.asked = false
		return c
	}
	if _, err := client.GetTeams(ctx); err != nil {
		return unread(err)
	}
	return Check{Status: OK, Detail: "Penpot accepts it"}
}

func file(ctx context.Context, _ Options) Check {
	link, err := canvas.ProjectFile()
	if err != nil {
		return Check{Status: Failed, Detail: design.OneLine(err.Error()), Fix: "repair or move that file, then " + fixConnect}
	}
	if link == nil {
		return Check{Status: Failed, Detail: "the project is not connected to a Penpot file", Fix: fixConnect}
	}
	f, err := read(ctx, link.FileID)
	if err != nil {
		return unread(err)
	}
	return Check{Status: OK, Detail: f.String()}
}

func tools(ctx context.Context, _ Options) Check {
	designs, err := hubport.Try(ctx)
	if err != nil {
		return Check{Status: Failed, Detail: design.OneLine(err.Error()), Fix: "dendrite motor start penpot --verify-mcp", asked: true}
	}
	return Check{Status: OK, Detail: fmt.Sprintf("penpot_files lists %d designs", designs)}
}

func agents(_ context.Context, o Options) Check {
	if missing := bootstrap.MissingAgentFiles(o.Root); len(missing) > 0 {
		return Check{Status: Warning, Detail: "agents miss the dendrite MCP server or the design skill: " + strings.Join(missing, ", "), Fix: fixPrepare}
	}
	return Check{Status: OK, Detail: "every agent has the dendrite MCP server and the design skill"}
}

// hook looks for the post-merge hook where git does. Without the back-sync nothing depends on it.
func hook(ctx context.Context, o Options) Check {
	set, err := directive.Load(o.Root)
	if err != nil {
		return Check{Status: Failed, Detail: design.OneLine(err.Error()), Fix: "correct the file, then check it with dendrite directive list"}
	}
	missing := Check{Status: Warning, Detail: "the post-merge hook is not installed; only the back-sync needs it", Fix: fixPrepare}
	if set.Penpot.Sync {
		missing.Status, missing.Detail = Failed, "penpot.sync is on, but the post-merge hook is not installed"
	}
	dir, err := git(ctx, o.Root, "rev-parse", "--git-path", "hooks")
	if err != nil {
		missing.Detail, missing.Fix = "not a git repository, so there is no post-merge hook", "git init && "+fixPrepare
		return missing
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(o.Root, dir)
	}
	path := filepath.Join(dir, "post-merge")
	if runs(path) {
		if set.Penpot.Sync {
			return Check{Status: OK, Detail: "after a merge it writes the status of the code to the designs that tickets link"}
		}
		return Check{Status: OK, Detail: "it only shows what it would write, until dendrite directive set penpot.sync=true"}
	}
	if own, _ := git(ctx, o.Root, "config", "--get", "core.hooksPath"); own != "" && own != ".githooks" {
		missing.Fix = "add `dendrite hook post-merge || true` to " + path + " and make it executable"
	}
	return missing
}

// runs reports whether git would run the back-sync from the hook at path.
func runs(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.Mode()&0o111 == 0 {
		return false
	}
	script, _ := os.ReadFile(path)
	return strings.Contains(string(script), "dendrite hook post-merge")
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

func interactive(ctx context.Context, o Options) Check {
	if err := dial(ctx, o.Canvas); err != nil {
		return Check{Status: Warning, Detail: "optional: Penpot's own MCP server, which edits the canvas, does not answer",
			Fix: "start it and connect the plugin in the browser, then dendrite inter serve --upstream official_penpot (docs/guides/mcp-upstreams.md)"}
	}
	return Check{Status: OK, Detail: "Penpot's own MCP server answers; dendrite inter serve --upstream official_penpot lists its tools"}
}

func dial(ctx context.Context, address string) error {
	u, err := url.Parse(address)
	if err != nil {
		return err
	}
	conn, err := new(net.Dialer).DialContext(ctx, "tcp", u.Host)
	if err != nil {
		return err
	}
	return conn.Close()
}

func testCommands(_ context.Context, o Options) Check {
	if !o.TestCommands {
		return Check{Status: Warning, Detail: "optional: this dendrite has no `dendrite test plan` and `dendrite test run`",
			Fix: "dendrite update, once a release has them; until then dendrite rag search \"<step>\" finds helpers, and the project's own runner runs the tests"}
	}
	return Check{Status: OK, Detail: "dendrite test plan and dendrite test run"}
}

func program(name, fix string) func(context.Context, Options) Check {
	return found(name, "optional: "+name+" is not on PATH", fix, func() error {
		_, err := exec.LookPath(name)
		return err
	})
}

func browserTests(ctx context.Context, _ Options) Check {
	launcher, err := npmlauncher.Command(ctx)
	if err != nil {
		return Check{Status: Warning, Detail: "optional: " + err.Error(),
			Fix: "install Bun (https://bun.com) or Node.js (https://nodejs.org), or set " + npmlauncher.Env + " to the one that is installed (docs/guides/mcp-upstreams.md)"}
	}
	return Check{Status: OK, Detail: launcher.Args[0] + " starts them"}
}

func helper(name, use string) func(context.Context, Options) Check {
	return found("installed; it "+use, "optional: not installed; it "+use, "dendrite update", func() error {
		_, err := sidecar.DefaultLocator().Locate(name)
		return err
	})
}

// found is the check of an optional program that look finds.
func found(there, missing, fix string, look func() error) func(context.Context, Options) Check {
	return func(context.Context, Options) Check {
		if look() != nil {
			return Check{Status: Warning, Detail: missing, Fix: fix}
		}
		return Check{Status: OK, Detail: there}
	}
}
