// Package upstreams adds the tools of external MCP servers to Dendrite's: the Playwright test server, and Penpot's
// own MCP server for a person who has Penpot open in a browser. Both are off until they are named, so the server
// starts at once and needs no Bun or Node.js, no network and no Penpot.
package upstreams

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yasuomaidana/dendrite-mcp-hub/pkg/mcpserver"
	"github.com/yasuomaidana/dendrite-mcp-hub/pkg/testhub"
	"github.com/yasuomaidana/dendrite-mcp-hub/pkg/upstream"

	"Dendrite/pkg/npmlauncher"
	"Dendrite/pkg/statedir"
)

const (
	// Env names the upstreams to connect to, separated by commas.
	Env = "DENDRITE_MCP_UPSTREAMS"
	// StatusTool says which upstreams answer, which are off, and why one is down.
	StatusTool = "dendrite_upstream_status"
)

const (
	// connectTimeout is long enough for bunx or npx to download a package on a slow network.
	connectTimeout = time.Minute
	// callTimeout is long enough for the first start of a browser, which takes longer than the 30 s that the
	// transport gives a call without a deadline.
	callTimeout = 2 * time.Minute
)

// known lists every upstream, all of them off.
func known() []upstream.Entry {
	dir, _ := os.Getwd() // without one the output is not kept apart by working copy
	browser := npmlauncher.Playwright(testhub.PlaywrightOptions{
		OutputDir: filepath.Join(statedir.Resolve(".dendrite/playwright"), filepath.Base(dir)),
	})
	return []upstream.Entry{
		{Name: browser.Prefix, Command: browser.Command, Args: browser.Args, PassEnv: browser.PassEnv, Problem: browser.Problem, Disabled: true},
		upstream.OfficialPenpot(),
	}
}

// Names are the upstreams that can be enabled.
func Names() []string {
	var out []string
	for _, e := range known() {
		out = append(out, e.Name)
	}
	return out
}

// Entries lists every known upstream, with the named ones on. Empty names are ignored.
func Entries(names ...string) ([]upstream.Entry, error) {
	entries := known()
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		i := slices.IndexFunc(entries, func(e upstream.Entry) bool { return e.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("unknown MCP upstream %q: use %s", name, strings.Join(Names(), ", "))
		}
		entries[i].Disabled = false
	}
	return entries, nil
}

// Connect connects to the entries that are on and adds their tools and the status tool to srv. One that is down has
// no tools, and the status tool says why. The caller closes the result, which stops the servers it started.
func Connect(ctx context.Context, srv *mcpserver.Server, entries []upstream.Entry) *upstream.Proxy {
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	links := upstream.Register(ctx, srv, StatusTool, entries...)
	for _, tool := range srv.ListTools() {
		if slices.ContainsFunc(entries, func(e upstream.Entry) bool { return strings.HasPrefix(tool.Name, e.Name+"_") }) {
			handler, _ := srv.Handler(tool.Name)
			srv.RegisterTool(tool, patient(handler))
		}
	}
	return links
}

// patient gives a call more time than the transport's default.
func patient(handler mcpserver.ToolHandler) mcpserver.ToolHandler {
	return func(ctx context.Context, args map[string]interface{}) (*mcpserver.CallToolResult, error) {
		ctx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()
		return handler(ctx, args)
	}
}
