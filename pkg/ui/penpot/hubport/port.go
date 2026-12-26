// Package hubport lets agents read Penpot designs: it is the port behind the hub's read-only penpot_* MCP tools,
// over Penpot's RPC API and the design types of pkg/ui/penpot/design.
package hubport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/yasuomaidana/dendrite-mcp-hub/pkg/mcpserver"
	hub "github.com/yasuomaidana/dendrite-mcp-hub/pkg/penpot"

	"Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/rpc"
)

// retryAfter is how long Verify leaves a Penpot alone that did not answer.
const retryAfter = 500 * time.Millisecond

// Port reads designs with an access token.
type Port struct{ client *rpc.Client }

var _ hub.Port = Port{}

// New is a port over client.
func New(client *rpc.Client) Port { return Port{client} }

// Register adds the penpot_* tools, for the Penpot and the access token of the environment. It contacts nothing.
// Without a token the tools are listed and every call says what is missing.
func Register(srv *mcpserver.Server) {
	var port hub.Port
	if client, err := rpc.NewFromEnv(); err == nil {
		port = New(client)
	}
	hub.Register(srv, port, hub.Options{Secrets: []string{os.Getenv(rpc.TokenEnv)}})
}

// Try calls penpot_files once, the way an agent does, and returns how many designs it finds. It fails with the text
// the agent would get when Penpot or the token is broken.
func Try(ctx context.Context) (int, error) {
	srv := mcpserver.NewServer(mcpserver.ServerConfig{})
	Register(srv)
	files, _ := srv.Handler("penpot_files")
	res, _ := files(ctx, map[string]any{}) // the hub reports every failure in the result
	text := mcpserver.ContentText(res)
	if res.IsError {
		return 0, errors.New(text)
	}
	var list struct{ Total int }
	_ = json.Unmarshal([]byte(text), &list) // the hub wrote it
	return list.Total, nil
}

// Verify is Try for a Penpot that may still be starting, which takes most of a minute: one that does not answer is
// asked again until wait is over.
func Verify(ctx context.Context, wait time.Duration) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	for {
		designs, err := Try(ctx)
		if err == nil || !strings.Contains(err.Error(), hub.ErrUnreachable.Error()) {
			return designs, err
		}
		select {
		case <-time.After(retryAfter):
		case <-ctx.Done():
			return 0, err
		}
	}
}

// Files lists the designs of every project of every team the token's owner is in.
func (p Port) Files(ctx context.Context) ([]hub.File, error) {
	teams, err := p.client.GetTeams(ctx)
	if err != nil {
		return nil, explain(err, "teams")
	}
	var out []hub.File
	for _, team := range teams {
		projects, err := p.client.GetProjects(ctx, team.ID)
		if err != nil {
			return nil, explain(err, "team "+team.ID)
		}
		for _, project := range projects {
			files, err := p.client.GetProjectFiles(ctx, project.ID)
			if err != nil {
				return nil, explain(err, "project "+project.ID)
			}
			for _, f := range files {
				out = append(out, hub.File{ID: f.ID, Name: f.Name, Project: project.Name, Team: team.Name, Revision: f.Revn})
			}
		}
	}
	return out, nil
}

// Tokens lists the definitions that count of the design tokens. Library colours and typographies are not tokens.
func (p Port) Tokens(ctx context.Context, fileID string) ([]hub.Token, error) {
	f, err := design.Read(ctx, p.client, fileID)
	if err != nil {
		return nil, explain(err, "file "+fileID)
	}
	f.Tokens = slices.DeleteFunc(f.Tokens, func(t design.Token) bool { return t.Set == "" })
	inForce := map[string][]design.Token{}
	var out []hub.Token
	for _, t := range f.Tokens {
		if inForce[t.Name] == nil {
			inForce[t.Name] = f.Definitions(t.Name)
		}
		if slices.Contains(inForce[t.Name], t) {
			out = append(out, token(t))
		}
	}
	return out, nil
}

func token(t design.Token) hub.Token {
	out := hub.Token{Name: t.Name, Type: t.Type, Value: t.Value, Resolved: t.Resolved, Set: t.Set, Description: t.Description}
	if fields := t.Fields(); fields != nil {
		out.Value, out.Resolved, out.Fields = "", "", fields
	}
	return out
}

// Components lists the library components, all variants of one together.
func (p Port) Components(ctx context.Context, fileID string) ([]hub.Component, error) {
	f, err := design.Read(ctx, p.client, fileID)
	if err != nil {
		return nil, explain(err, "file "+fileID)
	}
	out := make([]hub.Component, len(f.Components))
	for i, c := range f.Components {
		at := strings.LastIndex(c.Name, "/") // a name has no slash: Penpot makes a path of it
		out[i] = hub.Component{ID: c.ID, Name: c.Name[at+1:], Path: c.Name[:max(at, 0)],
			Link: &hub.Link{FileID: fileID, PageID: c.PageID, FrameID: c.FrameID}}
		for _, prop := range c.Props {
			out[i].Props = append(out[i].Props, hub.Prop(prop))
		}
		for _, v := range c.Variants {
			out[i].Variants = append(out[i].Variants, hub.Variant(v))
		}
	}
	return out, nil
}

// Pages lists the pages of a file.
func (p Port) Pages(ctx context.Context, fileID string) ([]hub.Page, error) {
	f, err := p.layers(ctx, fileID)
	if err != nil {
		return nil, err
	}
	var out []hub.Page
	for _, id := range f.Data.Pages {
		out = append(out, hub.Page{ID: id, Name: f.Data.PagesIndex[id].Name})
	}
	return out, nil
}

// Frames lists the boards of one page, or of all pages, without their layers.
func (p Port) Frames(ctx context.Context, fileID, pageID string) ([]hub.Frame, error) {
	f, err := p.layers(ctx, fileID)
	if err != nil {
		return nil, err
	}
	pages := f.Data.Pages
	if pageID != "" {
		if !slices.Contains(pages, pageID) {
			return nil, fmt.Errorf("%w: page %s", hub.ErrNotFound, pageID)
		}
		pages = []string{pageID}
	}
	var out []hub.Frame
	for _, id := range pages {
		for _, board := range f.Data.PagesIndex[id].boards() {
			out = append(out, hub.Frame{Link: hub.Link{FileID: fileID, PageID: id, FrameID: board.ID}, Layer: board})
		}
	}
	return out, nil
}

// Frame reads a board and everything in it.
func (p Port) Frame(ctx context.Context, link hub.Link) (hub.Frame, error) {
	f, err := p.layers(ctx, link.FileID)
	if err != nil {
		return hub.Frame{}, err
	}
	page := f.Data.PagesIndex[link.PageID]
	if page.Objects[link.FrameID].Type != "frame" {
		return hub.Frame{}, fmt.Errorf("%w: frame %s on page %s", hub.ErrNotFound, link.FrameID, link.PageID)
	}
	return hub.Frame{Link: link, Layer: page.layer(link.FrameID, shape{}, map[string]bool{})}, nil
}

// ExportSVG always fails: Penpot's exporter reads the design with its caller's session cookie and takes no token.
func (Port) ExportSVG(context.Context, hub.Link) (string, error) { return "", hub.ErrNeedsSession }

func (p Port) layers(ctx context.Context, fileID string) (file, error) {
	var f file
	return f, explain(p.client.Call(ctx, "get-file", map[string]any{"id": fileID}, &f), "file "+fileID)
}

// explain says in the hub's terms why what could not be read; nil stays nil.
func explain(err error, what string) error {
	if errors.Is(err, rpc.ErrUnreachable) {
		return fmt.Errorf("%w: %w", hub.ErrUnreachable, err)
	}
	var answer *rpc.Error
	if !errors.As(err, &answer) {
		return err
	}
	switch answer.Status {
	case http.StatusUnauthorized:
		return fmt.Errorf("%w: penpot refused the access token (%w)", hub.ErrNotConfigured, err)
	case http.StatusNotFound:
		return fmt.Errorf("%w: %s (%w)", hub.ErrNotFound, what, err)
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return fmt.Errorf("%w: %w", hub.ErrUnreachable, err)
	}
	return err
}
