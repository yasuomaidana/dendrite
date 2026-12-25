package upstreams

import (
	"bufio"
	"context"
	"errors"
	"io"

	"github.com/yasuomaidana/dendrite-mcp-hub/pkg/mcpserver"
	"github.com/yasuomaidana/dendrite-mcp-hub/pkg/upstream"
)

// Serve serves srv and the tools of the entries that are on until the client closes in or ctx ends, and returns
// when every server it started is gone. The first request, initialize, is answered at once; the ones after it, such
// as the list of tools, wait until the upstreams are connected or given up.
func Serve(ctx context.Context, srv *mcpserver.Server, in io.Reader, out io.Writer, entries []upstream.Entry) (err error) {
	ctx, cancel := context.WithCancel(ctx)
	var links *upstream.Proxy
	connected := make(chan struct{})
	go func() {
		defer close(connected)
		links = Connect(ctx, srv, entries)
	}()
	defer func() {
		cancel()
		<-connected
		err = errors.Join(err, links.Close())
	}()
	served := make(chan error, 1)
	go func() { served <- srv.ServeStdio(ctx, hold(in, connected), out) }()
	select {
	case err = <-served:
		return err
	case <-ctx.Done(): // ServeStdio may still wait for a line
		return nil
	}
}

// hold passes the first line of in through, and the rest after connected is closed.
func hold(in io.Reader, connected <-chan struct{}) io.Reader {
	r, w := io.Pipe()
	go func() {
		lines := bufio.NewReader(in)
		first, err := lines.ReadBytes('\n')
		_, _ = w.Write(first)
		if err == nil {
			_, err = lines.Peek(1) // a client that leaves now is not kept waiting
		}
		if err == nil {
			<-connected
			_, err = io.Copy(w, lines)
		}
		_ = w.CloseWithError(err)
	}()
	return r
}
