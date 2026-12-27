package upstreams

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yasuomaidana/dendrite-mcp-hub/pkg/mcphttp"
	"github.com/yasuomaidana/dendrite-mcp-hub/pkg/mcpserver"
	"github.com/yasuomaidana/dendrite-mcp-hub/pkg/upstream"

	"Dendrite/pkg/mcpserver/upstreams/upstreamtest"
	"Dendrite/pkg/npmlauncher"
	"Dendrite/pkg/npmlauncher/launchertest"
	"Dendrite/pkg/testkit"
)

func newServer() *mcpserver.Server { return mcpserver.NewServer(mcpserver.ServerConfig{}) }

func call(t *testing.T, srv *mcpserver.Server, tool string) string {
	t.Helper()
	handler, ok := srv.Handler(tool)
	if !ok {
		t.Fatalf("%s is not listed", tool)
	}
	return mcpserver.ContentText(testkit.Build(t, func() (*mcpserver.CallToolResult, error) {
		return handler(context.Background(), map[string]any{})
	}))
}

func enabled(t *testing.T, names ...string) []upstream.Entry {
	t.Helper()
	return testkit.Build(t, func() ([]upstream.Entry, error) { return Entries(names...) })
}

func TestEverythingIsOffUntilItIsNamed(t *testing.T) {
	server := upstreamtest.Install(t)
	srv := newServer()
	links := Connect(context.Background(), srv, enabled(t, "", " "))
	testkit.Contains(t, call(t, srv, StatusTool), `"official_penpot": "disabled"`, `"playwright": "disabled"`)
	testkit.Equal(t, "tools", len(srv.ListTools()), 1)
	testkit.Check(t, links.Close())
	testkit.Equal(t, "a server was started", server.Started(), false)
}

func TestAnUnknownNameIsRefused(t *testing.T) {
	_, err := Entries("playwright", "selenium")
	if err == nil {
		t.Fatal("want an error")
	}
	testkit.Contains(t, err.Error(), `"selenium"`, "playwright, official_penpot")
}

func TestPlaywrightRunsUntilItIsClosed(t *testing.T) {
	for setting, command := range map[string]string{"bun": "bunx @playwright/mcp@", "npx": "npx -y @playwright/mcp@", "": "bunx @playwright/mcp@"} {
		t.Run("launcher "+setting, func(t *testing.T) {
			server := upstreamtest.Install(t)
			t.Setenv(npmlauncher.Env, setting)
			srv := newServer()
			links := Connect(context.Background(), srv, enabled(t, "playwright"))
			testkit.Contains(t, call(t, srv, StatusTool), `"playwright": "ok: 1 tools"`, `"official_penpot": "disabled"`)
			testkit.Contains(t, call(t, srv, "playwright_browser_navigate"), "opened with "+command, "--headless", "--output-dir")
			testkit.Check(t, links.Close())
			server.CheckGone()
		})
	}
}

func TestALauncherThatCannotStartIsExplained(t *testing.T) {
	for setting, want := range map[string][]string{
		"bun":  {npmlauncher.Env, "install Bun", `set the launcher to \"npx\"`},
		"yarn": {npmlauncher.Env, `\"yarn\" is unknown`, `\"bun\" or \"npx\"`},
	} {
		t.Run(setting, func(t *testing.T) {
			launchertest.Only(t, "npx") // it is not used instead
			t.Setenv(npmlauncher.Env, setting)
			srv := newServer()
			links := Connect(context.Background(), srv, enabled(t, "playwright"))
			testkit.Contains(t, call(t, srv, StatusTool), append(want, `"playwright": "unavailable: `)...)
			testkit.Check(t, links.Close())

			off := newServer()
			links = Connect(context.Background(), off, enabled(t))
			testkit.Contains(t, call(t, off, StatusTool), `"playwright": "disabled"`)
			testkit.Check(t, links.Close())
		})
	}
}

func TestThePlaywrightServerDoesNotGetDendritesSecrets(t *testing.T) {
	for launcher := range launchertest.Programs {
		t.Run(launcher, func(t *testing.T) {
			server := upstreamtest.Install(t)
			t.Setenv(npmlauncher.Env, launcher)
			t.Setenv("PENPOT_ACCESS_TOKEN", "dummy-secret")
			t.Setenv("DENDRITE_ANY_NEW_KEY", "dummy-secret")
			t.Setenv("BUN_CONFIG_TOKEN", "dummy-secret")
			t.Setenv("PLAYWRIGHT_BROWSERS_PATH", "/browsers")
			links := Connect(context.Background(), newServer(), enabled(t, "playwright"))
			testkit.Check(t, links.Close())
			got := server.Environment()
			testkit.Contains(t, got, "\nPATH\n", "\nPLAYWRIGHT_BROWSERS_PATH\n")
			testkit.NotContains(t, got, "PENPOT_ACCESS_TOKEN", "DENDRITE_", "BUN_CONFIG_TOKEN")
			server.CheckGone()
		})
	}
}

func TestTheInteractivePenpotIsReachedByItsAddress(t *testing.T) {
	canvas := newServer()
	mcpserver.AddTool(canvas, "execute_code", "Run code", mcpserver.PropsSchema(map[string]any{}),
		func(ctx context.Context, _ map[string]any) (*mcpserver.CallToolResult, error) {
			return mcpserver.TextResult("Tool execution failed: no plugin is connected"), nil
		})
	web := httptest.NewServer(mcphttp.Handler(canvas, mcphttp.Options{}))
	defer web.Close()

	entries := enabled(t, "official_penpot")
	testkit.Equal(t, "address", entries[1].URL, "http://localhost:4401/mcp")
	entries[1].URL = web.URL
	srv := newServer()
	links := Connect(context.Background(), srv, entries)
	defer links.Close()
	testkit.Contains(t, call(t, srv, StatusTool), `"official_penpot": "ok: 1 tools"`)
	testkit.Contains(t, call(t, srv, "official_penpot_execute_code"), "no plugin is connected")
}

func TestAnUpstreamThatIsDownHasAReason(t *testing.T) {
	web := httptest.NewServer(http.NotFoundHandler())
	web.Close()
	launchertest.Only(t, "")
	entries := enabled(t, "playwright", "official_penpot")
	entries[1].URL = web.URL
	srv := newServer()
	links := Connect(context.Background(), srv, entries)
	defer links.Close()
	testkit.Contains(t, call(t, srv, StatusTool), `"playwright": "unavailable: `, "install Bun", "or Node.js", `"official_penpot": "unavailable: `)
}

const (
	discover   = `{"jsonrpc":"2.0","id":0,"method":"server/discover","params":{}}` + "\n" // some clients ask this first
	initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}` + "\n"
	listTools  = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n"
	callStatus = `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"` + StatusTool + `"}}` + "\n"
)

// session is a running Serve and its client's side.
type session struct {
	in   *io.PipeWriter
	out  chan string // what it writes, one item for each write
	done chan error
}

type writes chan string

func (w writes) Write(p []byte) (int, error) { w <- string(p); return len(p), nil }

// start runs serve, which holds the list of tools for at most wait.
func start(t *testing.T, ctx context.Context, wait time.Duration, names ...string) session {
	t.Helper()
	r, w := io.Pipe()
	s := session{in: w, out: make(writes, 8), done: make(chan error, 1)}
	entries := enabled(t, names...)
	go func() { s.done <- serve(ctx, newServer(), r, writes(s.out), entries, wait) }()
	return s
}

func receive[T any](t *testing.T, what string, from <-chan T) T {
	t.Helper()
	select {
	case v := <-from:
		return v
	case <-time.After(upstreamtest.Limit):
		t.Fatalf("no %s", what)
		panic("unreachable")
	}
}

func TestServeAnswersInitializeBeforeTheUpstreamsAndListsThemAfterwards(t *testing.T) {
	server := upstreamtest.Install(t)
	resume := server.Pause()
	s := start(t, context.Background(), 2*upstreamtest.Limit, "playwright")
	_, _ = io.WriteString(s.in, discover)
	testkit.Contains(t, receive(t, "answer to server/discover", s.out), `"id":0`)
	_, _ = io.WriteString(s.in, initialize)
	testkit.Contains(t, receive(t, "answer to initialize", s.out), `"id":1`)
	server.WaitStarted()
	_, _ = io.WriteString(s.in, listTools)
	select {
	case early := <-s.out:
		t.Errorf("tools listed before the upstream answered: %s", early)
	case <-time.After(100 * time.Millisecond):
	}
	resume()
	testkit.Contains(t, receive(t, "list of tools", s.out), `"playwright_browser_navigate"`, StatusTool)
	_ = s.in.Close()
	testkit.Equal(t, "error", receive(t, "end after the client left", s.done), nil)
	server.CheckGone()
}

func TestServeListsItsOwnToolsWhenAnUpstreamHangs(t *testing.T) {
	server := upstreamtest.Install(t)
	resume := server.Pause()
	s := start(t, context.Background(), 50*time.Millisecond, "playwright")
	ask := func(line string) string {
		_, _ = io.WriteString(s.in, line)
		return receive(t, "answer to "+line, s.out)
	}
	ask(initialize)
	server.WaitStarted()
	early := ask(listTools)
	testkit.Contains(t, early, StatusTool)
	testkit.NotContains(t, early, "playwright_browser_navigate")
	testkit.Contains(t, ask(callStatus), `\"playwright\": \"connecting: `, `\"official_penpot\": \"disabled\"`)
	resume()
	listed := func() bool { return strings.Contains(ask(listTools), `"playwright_browser_navigate"`) }
	testkit.Equal(t, "its tool is listed once it answers", upstreamtest.Eventually(upstreamtest.Limit, listed), true)
	testkit.Contains(t, ask(callStatus), `\"playwright\": \"ok: 1 tools\"`)
	_ = s.in.Close()
	testkit.Equal(t, "error", receive(t, "end after the client left", s.done), nil)
	server.CheckGone()
}

func TestServeEndsWithItsContext(t *testing.T) {
	server := upstreamtest.Install(t)
	server.Pause() // also while it still connects
	ctx, cancel := context.WithCancel(context.Background())
	s := start(t, ctx, listWait, "playwright")
	server.WaitStarted()
	cancel()
	testkit.Equal(t, "error", receive(t, "end after the cancellation", s.done), nil)
	server.CheckGone()
}

func TestServeAnswersRequestsThatArriveAtOnce(t *testing.T) {
	never := func(ctx context.Context, srv *mcpserver.Server, in io.Reader, out io.Writer, entries []upstream.Entry) error {
		return serve(ctx, srv, in, out, entries, 24*time.Hour) // with no upstream on, nothing waits for the time to pass
	}
	for _, run := range []func(context.Context, *mcpserver.Server, io.Reader, io.Writer, []upstream.Entry) error{Serve, never} {
		var out strings.Builder
		testkit.Check(t, run(context.Background(), newServer(), strings.NewReader(initialize+listTools), &out, enabled(t)))
		testkit.Equal(t, "answers", strings.Count(out.String(), "\n"), 2)
		testkit.Contains(t, out.String(), StatusTool)
	}
}
