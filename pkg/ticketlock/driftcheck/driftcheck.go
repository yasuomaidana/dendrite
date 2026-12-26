// Package driftcheck compares the Penpot designs a ticket links with the code of a working copy and keeps the
// differences in one comment on the ticket.
package driftcheck

import (
	"context"

	"Dendrite/pkg/personalcontext/canvas"
	"Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/drift"
	"Dendrite/pkg/ui/penpot/rpc"
)

// Linked compares the designs linked to a ticket with the code in dir; nil when nothing is linked.
func Linked(ctx context.Context, dir, ticket string) *drift.Report {
	links, err := canvas.NewPenpotUIBridge(nil, "").FrameLinks(ticket)
	if err != nil {
		return &drift.Report{Incomplete: true, Notes: []string{design.Unavailable(err).Note}}
	}
	return drift.Check(ctx, dir, links, func() (design.Caller, error) { return rpc.NewFromEnv() })
}

// Board keeps one comment of a kind on a ticket; the ticket lifecycle is one.
type Board interface {
	KeptComment(ctx context.Context, ticket, kind string) (id, mark, text string, err error)
	KeepComment(ctx context.Context, ticket, id, kind, mark, body string) error
}

const kind = "drift"

// Report keeps the drift of a ticket in one comment: added with the first difference, edited when the differences
// change or end, and left alone when it already says the same. A check that is not complete is said to be so, keeps the
// earlier differences it could not compare again, and never ends the list.
func Report(ctx context.Context, b Board, ticket string, rep *drift.Report) error {
	id, listed, text, err := b.KeptComment(ctx, ticket, kind)
	if err != nil {
		return err
	}
	mark, body := rep.Comment(text)
	if listed == mark {
		return nil
	}
	if body == "" {
		if id == "" || rep.Incomplete { // a design that was not read does not prove the drift is gone
			return nil
		}
		body = "No difference between the Penpot design and the code is found any more."
	}
	return b.KeepComment(ctx, ticket, id, kind, mark, body)
}
