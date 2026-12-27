package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"Dendrite/pkg/dotenv"
	"Dendrite/pkg/mcpserver/upstreams"
	"Dendrite/pkg/mcpserver/upstreams/upstreamtest"
	"Dendrite/pkg/npmlauncher"
	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ui/penpot/penpottest"
	"Dendrite/pkg/ui/penpot/rpc"
)

// asDendrite makes this test binary run as the dendrite command.
const asDendrite = "DENDRITE_TEST_AS_DENDRITE"

// host is a `dendrite inter serve` process and the MCP client that started it, the one of the official Go SDK.
type host struct {
	*mcp.ClientSession
	cmd *exec.Cmd
}

// startHost starts program with `inter serve` and args, and connects to it.
func startHost(t *testing.T, program string, args ...string) host {
	t.Helper()
	cmd := exec.Command(program, append([]string{"inter", "serve"}, args...)...)
	cmd.Env = append(os.Environ(), asDendrite+"=1")
	cmd.Stderr = os.Stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "dendrite-test", Version: "1"}, nil)
	session := testkit.Build(t, func() (*mcp.ClientSession, error) {
		return client.Connect(context.Background(), &mcp.CommandTransport{Command: cmd, TerminateDuration: upstreamtest.Limit}, nil)
	})
	t.Cleanup(func() { _ = session.Close() })
	return host{session, cmd}
}

func startSelf(t *testing.T, args ...string) host {
	t.Helper()
	return startHost(t, testkit.Build(t, os.Executable), args...)
}

func (h host) tools(t *testing.T) []string {
	t.Helper()
	list := testkit.Build(t, func() (*mcp.ListToolsResult, error) { return h.ListTools(context.Background(), nil) })
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	return names
}

// call calls a tool and returns the text of its answer, and whether it is a tool error.
func (h host) call(t *testing.T, tool string, args map[string]any) (string, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	res := testkit.Build(t, func() (*mcp.CallToolResult, error) {
		return h.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	})
	text := ""
	for _, c := range res.Content {
		if item, ok := c.(*mcp.TextContent); ok {
			text += item.Text
		}
	}
	return text, res.IsError
}

var penpotTools = []string{"penpot_components", "penpot_export_svg", "penpot_files", "penpot_frame", "penpot_frames",
	"penpot_pages", "penpot_tokens", "penpot_tokens_css"}

// checkPenpot lists the penpot_* tools and asks each the questions about the two scratch designs.
func checkPenpot(t *testing.T, h host) {
	t.Helper()
	names := h.tools(t)
	for _, tool := range penpotTools {
		testkit.Equal(t, tool+" is listed", slices.Contains(names, tool), true)
	}
	penpottest.Check(t, func(tool string, args map[string]any) (string, bool) { return h.call(t, tool, args) })
}

func TestMCP_AClientReadsPenpotThroughTheProcess(t *testing.T) {
	recorded := penpottest.Serve()
	defer recorded.Close()
	t.Setenv(rpc.BaseURLEnv, recorded.URL)
	t.Setenv(rpc.TokenEnv, penpottest.Token)
	checkPenpot(t, startSelf(t))
}

func TestMCP_ServesWithoutPenpotAndWithoutNode(t *testing.T) {
	t.Setenv(rpc.BaseURLEnv, "http://127.0.0.1:1")
	t.Setenv(rpc.TokenEnv, "")
	t.Setenv("PATH", t.TempDir())
	h := startSelf(t)
	got, failed := h.call(t, "penpot_files", nil)
	testkit.Equal(t, "penpot_files is an error", failed, true)
	testkit.Contains(t, got, "penpot is not configured")
	status, _ := h.call(t, upstreams.StatusTool, nil)
	testkit.Contains(t, status, `"official_penpot": "disabled"`, `"playwright": "disabled"`)
}

// startWithPlaywright is a host whose Playwright server, the local stand-in, has answered.
func startWithPlaywright(t *testing.T) (host, upstreamtest.Server) {
	t.Helper()
	npx := upstreamtest.Install(t)
	h := startSelf(t, "--upstream", "playwright")
	testkit.Equal(t, "playwright_browser_navigate is listed", slices.Contains(h.tools(t), "playwright_browser_navigate"), true)
	got, _ := h.call(t, "playwright_browser_navigate", map[string]any{"url": "http://localhost"})
	testkit.Contains(t, got, "opened with")
	return h, npx
}

// An MCP client starts dendrite in a directory of its own, so the setting has to come from the user's file.
func TestMCP_TheLauncherIsChosenInTheUsersEnvFile(t *testing.T) {
	for _, tc := range []struct{ name, setting, status, answer string }{
		{"npx", "npx", `"playwright": "ok: 1 tools"`, "opened with npx -y @playwright/mcp@"},
		{"bun", "bun", `"playwright": "ok: 1 tools"`, "opened with bunx @playwright/mcp@"},
		{"unknown", "yarn", `\"yarn\" is unknown: set it to \"bun\" or \"npx\"`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := upstreamtest.Install(t)
			home := t.TempDir()
			testkit.WriteFile(t, filepath.Join(home, dotenv.FileName), npmlauncher.Env+"="+tc.setting+"\n", 0o600)
			t.Setenv("DENDRITE_HOME", home)
			t.Setenv(dotenv.EnvDisable, "")
			t.Chdir(t.TempDir())
			h := startSelf(t, "--upstream", "playwright")
			testkit.Equal(t, "penpot_files is listed", slices.Contains(h.tools(t), "penpot_files"), true)
			status, _ := h.call(t, upstreams.StatusTool, nil)
			testkit.Contains(t, status, tc.status)
			if tc.answer != "" {
				got, _ := h.call(t, "playwright_browser_navigate", nil)
				testkit.Contains(t, got, tc.answer)
			}
			testkit.Check(t, h.Close())
			testkit.Equal(t, "a server was started", server.Started(), tc.answer != "")
		})
	}
}

// Many clients give up on a server that does not list its tools within ten seconds or so. The limit here is higher,
// for a busy machine, and still far from the minute that an upstream gets to connect.
func TestMCP_AHangingUpstreamDoesNotHideDendritesOwnTools(t *testing.T) {
	npx := upstreamtest.Install(t)
	resume := npx.Pause()
	begin := time.Now() // to connect counts too
	h := startSelf(t, "--upstream", "playwright")
	testkit.Equal(t, "penpot_files is listed", slices.Contains(h.tools(t), "penpot_files"), true)
	if waited := time.Since(begin); waited > upstreamtest.Limit {
		t.Errorf("the list of tools took %s", waited)
	}
	status, _ := h.call(t, upstreams.StatusTool, nil)
	testkit.Contains(t, status, `"playwright": "connecting`, `"official_penpot": "disabled"`)

	resume()
	connected := func() bool {
		status, _ = h.call(t, upstreams.StatusTool, nil)
		return strings.Contains(status, `"playwright": "ok: 1 tools"`)
	}
	testkit.Equal(t, "playwright connects later", upstreamtest.Eventually(upstreamtest.Limit, connected), true)
	testkit.Equal(t, "its tool is listed then", slices.Contains(h.tools(t), "playwright_browser_navigate"), true)
}

func TestMCP_ServersStopWhenTheClientClosesStdin(t *testing.T) {
	h, npx := startWithPlaywright(t)
	testkit.Check(t, h.Close()) // it closes stdin, and fails unless dendrite then ends with exit code 0
	npx.CheckGone()
}

func TestMCP_ServersStopWhenDendriteIsStopped(t *testing.T) {
	for name, signal := range map[string]os.Signal{"Ctrl-C": os.Interrupt, "terminated": syscall.SIGTERM, "terminal closed": syscall.SIGHUP} {
		t.Run(name, func(t *testing.T) {
			h, npx := startWithPlaywright(t)
			testkit.Check(t, h.cmd.Process.Signal(signal))
			npx.CheckGone() // stdin is still open: it is the signal that ends them
			testkit.Check(t, h.Close())
		})
	}
}

// Nothing can act on SIGKILL. The server sees its stdin close, and one that respects that leaves.
func TestMCP_APoliteServerStopsWhenDendriteIsKilled(t *testing.T) {
	npx := upstreamtest.Install(t)
	npx.Polite()
	h := startSelf(t, "--upstream", "playwright")
	h.tools(t)
	testkit.Check(t, h.cmd.Process.Kill())
	npx.CheckGone()
}
