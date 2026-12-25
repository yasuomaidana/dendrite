package bridge

import (
	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/cmd/dendrite/internal/clitest"
	"Dendrite/pkg/mcpserver"
	"Dendrite/pkg/mcpserver/upstreams"
	"Dendrite/pkg/mcpserver/upstreams/upstreamtest"
	"Dendrite/pkg/testkit"
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestBuildSynapseMCPServerUnknown(t *testing.T) {
	t.Setenv("DENDRITE_HOME", t.TempDir())
	if _, err := buildSynapseMCPServer("missing"); err == nil {
		t.Fatal("expected error for an unknown synapse")
	}
}

func TestInter_Commands(t *testing.T) {
	t.Setenv("DENDRITE_HOME", t.TempDir())
	if out, code := cliOutput(t, "inter", "tools"); code != cli.ExitOK || !strings.Contains(out, "Registered Dendrite MCP Tools") {
		t.Fatalf("tools: exit %d\n%s", code, out)
	}
	if out, code := cliOutput(t, "mcp", "list", "--json"); code != cli.ExitOK || !strings.HasPrefix(strings.TrimSpace(out), "[") {
		t.Fatalf("tools --json: exit %d\n%s", code, out)
	}
	cases := []struct {
		args []string
		code int
	}{
		{[]string{"inter", "call", "no_such_tool"}, cli.ExitError},
		{[]string{"inter", "call", "x", "{not json"}, cli.ExitUsage},
		{[]string{"inter", "call"}, cli.ExitUsage},
		{[]string{"inter", "tools", "--synapse", "missing"}, cli.ExitError},
		{[]string{"inter", "serve", "--synapse=missing"}, cli.ExitError},
		{[]string{"inter", "serve", "--synapse=x", "--upstream", "playwright"}, cli.ExitUsage},
		{[]string{"inter", "serve", "--upstream", "selenium"}, cli.ExitUsage},
		{[]string{"inter", "tools", "--profile", "huge"}, cli.ExitUsage},
	}
	for _, c := range cases {
		if out, code := cliOutput(t, c.args...); code != c.code {
			t.Errorf("%v: exit %d, want %d\n%s", c.args, code, c.code, out)
		}
	}
}

func TestInter_ServeEOF(t *testing.T) {
	cmd := NewInterCmd()
	cmd.SetIn(strings.NewReader(""))
	var buf bytes.Buffer
	if err := clitest.RunWith(context.Background(), &buf, cmd, "inter", "serve"); err != nil {
		t.Fatalf("serve on empty stdin: %v", err)
	}
}

func TestInter_UpstreamsAreOffByDefaultAndTheirStatusIsVisible(t *testing.T) {
	npx := upstreamtest.Install(t)
	out, code := cliOutput(t, "inter", "call", upstreams.StatusTool)
	testkit.Equal(t, "exit code", code, cli.ExitOK)
	testkit.Contains(t, out, `\"official_penpot\": \"disabled\"`, `\"playwright\": \"disabled\"`)
	testkit.Equal(t, "npx was started", npx.Started(), false)
}

func TestInter_AnUpstreamIsEnabledByFlagOrEnvironmentAndStoppedAfterwards(t *testing.T) {
	for name, tc := range map[string]struct {
		env  string
		args []string
	}{
		"flag":        {"", []string{"inter", "tools", "--upstream", "playwright"}},
		"environment": {" playwright,", []string{"inter", "tools"}},
	} {
		t.Run(name, func(t *testing.T) {
			npx := upstreamtest.Install(t)
			t.Setenv(upstreams.Env, tc.env)
			out, code := cliOutput(t, tc.args...)
			testkit.Equal(t, "exit code", code, cli.ExitOK)
			testkit.Contains(t, out, "playwright_browser_navigate", "penpot_files", upstreams.StatusTool)
			npx.CheckGone()
		})
	}
}

func TestInter_AnInterruptedCallDoesNotWaitForItsTool(t *testing.T) {
	npx := upstreamtest.Install(t)
	ctx, cancel := context.WithCancel(context.Background())
	err := interServer{upstreams: []string{"playwright"}}.connected(ctx, func(context.Context, *mcpserver.Server) error {
		cancel()
		select {}
	})
	testkit.Equal(t, "canceled", errors.Is(err, context.Canceled), true)
	npx.CheckGone()
}
