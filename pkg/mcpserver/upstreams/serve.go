package upstreams

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/yasuomaidana/dendrite-mcp-hub/pkg/mcpserver"
	"github.com/yasuomaidana/dendrite-mcp-hub/pkg/upstream"
)

// listWait is how long after the start a list of tools waits for the upstreams. It is enough for a bunx or npx that
// has the package, and less than the ten seconds after which some clients give up on a server, with all of its tools.
const listWait = 5 * time.Second

// Serve serves srv and the tools of the entries that are on until the client closes in or ctx ends, and returns
// when every server it started is gone. Requests are answered at once until the first one that lists or calls tools:
// it waits until the upstreams are connected or given up, or listWait is over. The tools of an upstream that needs
// longer are added when it answers, and the status tool says until then that it is connecting.
func Serve(ctx context.Context, srv *mcpserver.Server, in io.Reader, out io.Writer, entries []upstream.Entry) error {
	return serve(ctx, srv, in, out, entries, listWait)
}

func serve(ctx context.Context, srv *mcpserver.Server, in io.Reader, out io.Writer, entries []upstream.Entry, wait time.Duration) (err error) {
	ctx, cancel := context.WithCancel(ctx)
	var links *upstream.Proxy
	connected := make(chan struct{})
	ready, release := context.WithTimeout(ctx, wait)
	announce(srv, entries)
	go func() {
		defer close(connected)
		defer release()
		links = Connect(ctx, srv, entries)
	}()
	defer func() {
		cancel()
		<-connected
		err = errors.Join(err, links.Close())
	}()
	served := make(chan error, 1)
	go func() { served <- srv.ServeStdio(ctx, hold(in, ready.Done()), out) }()
	select {
	case err = <-served:
		return err
	case <-ctx.Done(): // ServeStdio may still wait for a line
		return nil
	}
}

// announce adds a status tool that answers until Connect replaces it.
func announce(srv *mcpserver.Server, entries []upstream.Entry) {
	states := map[string]string{}
	for _, e := range entries {
		states[e.Name] = "disabled"
		if !e.Disabled {
			states[e.Name] = "connecting: its tools are not listed yet; ask for the list of tools again when this says ok"
		}
	}
	mcpserver.AddTool(srv, StatusTool, "Which upstream servers are running, and why the others are not",
		mcpserver.PropsSchema(map[string]any{}),
		func(context.Context, map[string]any) (*mcpserver.CallToolResult, error) {
			return mcpserver.JsonResult(states)
		})
}

// hold passes in through, up to the first request for tools, and the rest after ready is closed. A client can send
// more than initialize before that: the official Go client asks server/discover first.
func hold(in io.Reader, ready <-chan struct{}) io.Reader {
	r, w := io.Pipe()
	go func() {
		lines := bufio.NewReader(in)
		var err error
		for held := false; err == nil && !held; {
			var line []byte
			line, err = lines.ReadBytes('\n')
			if held = needsTools(line); held {
				<-ready
			}
			_, _ = w.Write(line)
		}
		if err == nil {
			_, err = io.Copy(w, lines)
		}
		_ = w.CloseWithError(err)
	}()
	return r
}

// needsTools says whether a message lists or calls tools.
func needsTools(message []byte) bool {
	var request struct{ Method string }
	return json.Unmarshal(message, &request) == nil && strings.HasPrefix(request.Method, "tools/")
}
