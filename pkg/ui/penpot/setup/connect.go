// Package setup connects a project to the Penpot file it is built from, and checks what work with designs needs. It
// reads Penpot and never writes to it.
package setup

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"Dendrite/pkg/personalcontext/canvas"
	"Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/rpc"
)

// connectTimeout bounds reading the file, which may be tens of megabytes.
const connectTimeout = 30 * time.Second

// Fixes that more than one problem has.
const (
	fixConnect = "dendrite cortex design connect '<file-url>' (in Penpot, open the file and copy the address)"
	fixService = "dendrite motor start penpot (or set " + rpc.BaseURLEnv + " to the Penpot you use)"
	// fixToken keeps the token out of the shell's history. Where nobody can type, read fails and nothing is stored.
	fixToken = "create a token in Penpot (Profile > Access tokens), run this and paste the token: " +
		"read -rs T && dendrite soma secrets ensure --set " + rpc.TokenEnv + `="$T"`
)

// File is a Penpot file in numbers.
type File struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Revn       int    `json:"revn"`
	Boards     int    `json:"boards"`
	Tokens     int    `json:"tokens"`
	Components int    `json:"components"`
}

// String is the file in one line; its name is written by whoever edits the design.
func (f File) String() string {
	return fmt.Sprintf("%s, revision %d: %d boards, %d tokens, %d components", design.OneLine(f.Name), f.Revn, f.Boards, f.Tokens, f.Components)
}

func read(ctx context.Context, id string) (*File, error) {
	client, err := rpc.NewFromEnv()
	if err != nil {
		return nil, err
	}
	f, err := design.Read(ctx, client, id)
	if err != nil {
		return nil, err
	}
	return &File{ID: f.ID, Name: f.Name, Revn: f.Revn, Boards: len(f.Frames), Tokens: len(f.Tokens), Components: len(f.Components)}, nil
}

// Connect makes the file that url points to the project's design and reads it once. A file that Penpot does not
// know is not stored. When Penpot could not be asked the link is stored, and the error says what to do.
func Connect(ctx context.Context, url string) (*File, error) {
	link, err := design.ParseURL(url)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	file, readErr := read(ctx, link.FileID)
	if status(readErr) == http.StatusNotFound {
		return nil, explained(readErr)
	}
	if err := canvas.ConnectProject(link); err != nil {
		return nil, err
	}
	if readErr != nil {
		return nil, fmt.Errorf("the link is stored, but the file could not be read: %w", explained(readErr))
	}
	return file, nil
}

func explained(err error) error {
	c := unread(err)
	return fmt.Errorf("%s\n    fix: %s", c.Detail, c.Fix)
}

// status is the HTTP status Penpot refused a call with, or 0.
func status(err error) int {
	var refused *rpc.Error
	if errors.As(err, &refused) {
		return refused.Status
	}
	return 0
}

// unread says why Penpot could not be read, and what to do about it.
func unread(err error) Check {
	c := Check{Status: Failed, Detail: design.OneLine(err.Error()), asked: true}
	switch {
	case errors.Is(err, rpc.ErrNoToken):
		c.Detail, c.Fix = rpc.TokenEnv+" is empty", fixToken
	case errors.Is(err, rpc.ErrUnreachable):
		c.Fix = fixService
	case status(err) == http.StatusUnauthorized, status(err) == http.StatusForbidden:
		c.Detail, c.Fix = "Penpot refused the access token", fixToken
	case status(err) == http.StatusNotFound:
		c.Detail = "there is no file with this id, or the token's owner may not read it"
		c.Fix = fixConnect + "; for a file on another Penpot set " + rpc.BaseURLEnv
	default:
		c.Fix = "dendrite motor health penpot"
	}
	return c
}
