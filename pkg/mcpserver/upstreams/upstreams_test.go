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
	npx := upstreamtest.Install(t)
	srv := newServer()
	links := Connect(context.Background(), srv, enabled(t, "", " "))
	testkit.Contains(t, call(t, srv, StatusTool), `"official_penpot": "disabled"`, `"playwright": "disabled"`)
	testkit.Equal(t, "tools", len(srv.ListTools()), 1)
	testkit.Check(t, links.Close())
	testkit.Equal(t, "npx was started", npx.Started(), false)
}

func TestAnUnknownNameIsRefused(t *testing.T) {
	_, err := Entries("playwright", "selenium")
	if err == nil {
		t.Fatal("want an error")
	}
	testkit.Contains(t, err.Error(), `"selenium"`, "playwright, official_penpot")
}

func TestPlaywrightRunsUntilItIsClosed(t *testing.T) {
	npx := upstreamtest.Install(t)
	srv := newServer()
	links := Connect(context.Background(), srv, enabled(t, "playwright"))
	testkit.Contains(t, call(t, srv, StatusTool), `"playwright": "ok: 1 tools"`, `"official_penpot": "disabled"`)
	testkit.Contains(t, call(t, srv, "playwright_browser_navigate"), "@playwright/mcp@", "--headless", "--output-dir")
	testkit.Check(t, links.Close())
	npx.CheckGone()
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
	t.Setenv("PATH", t.TempDir()) // no npx
	entries := enabled(t, "playwright", "official_penpot")
	entries[1].URL = web.URL
	srv := newServer()
	links := Connect(context.Background(), srv, entries)
	defer links.Close()
	testkit.Contains(t, call(t, srv, StatusTool), `"playwright": "unavailable: `, "npx", `"official_penpot": "unavailable: `)
}

const (
	initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}` + "\n"
	listTools  = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n"
)

// session is a running Serve and its client's side.
type session struct {
	in   *io.PipeWriter
	out  chan string // what it writes, one item for each write
	done chan error
}

type writes chan string

func (w writes) Write(p []byte) (int, error) { w <- string(p); return len(p), nil }

func serve(t *testing.T, ctx context.Context, names ...string) session {
	t.Helper()
	r, w := io.Pipe()
	s := session{in: w, out: make(writes, 8), done: make(chan error, 1)}
	entries := enabled(t, names...)
	go func() { s.done <- Serve(ctx, newServer(), r, writes(s.out), entries) }()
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
	npx := upstreamtest.Install(t)
	resume := npx.Pause()
	s := serve(t, context.Background(), "playwright")
	_, _ = io.WriteString(s.in, initialize)
	testkit.Contains(t, receive(t, "answer to initialize", s.out), `"id":1`)
	npx.WaitStarted()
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
	npx.CheckGone()
}

func TestServeEndsWithItsContext(t *testing.T) {
	npx := upstreamtest.Install(t)
	npx.Pause() // also while it still connects
	ctx, cancel := context.WithCancel(context.Background())
	s := serve(t, ctx, "playwright")
	npx.WaitStarted()
	cancel()
	testkit.Equal(t, "error", receive(t, "end after the cancellation", s.done), nil)
	npx.CheckGone()
}

func TestServeAnswersRequestsThatArriveAtOnce(t *testing.T) {
	var out strings.Builder
	testkit.Check(t, Serve(context.Background(), newServer(), strings.NewReader(initialize+listTools), &out, enabled(t)))
	testkit.Equal(t, "answers", strings.Count(out.String(), "\n"), 2)
	testkit.Contains(t, out.String(), StatusTool)
}
