package ticketlock

import (
	"context"
	"fmt"
	"regexp"

	"Dendrite/pkg/directive"
	"Dendrite/pkg/personalcontext/canvas"
	"Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/drift"
	"Dendrite/pkg/ui/penpot/rpc"
)

// DesignDrift compares the Penpot designs linked to a ticket with the code in dir; nil when nothing is linked.
func DesignDrift(ctx context.Context, dir, ticket string) *drift.Report {
	links, err := canvas.NewPenpotUIBridge(nil, "").FrameLinks(ticket)
	if err != nil {
		return &drift.Report{Incomplete: true, Notes: []string{design.Unavailable(err).Note}}
	}
	return drift.Check(ctx, dir, links, func() (design.Caller, error) { return rpc.NewFromEnv() })
}

// driftMarker opens the drift comment of a ticket and names the differences it lists.
var driftMarker = regexp.MustCompile(`\[dendrite:drift ([0-9a-f]+)\]`)

// ReportDrift keeps the drift of a ticket in one comment: added with the first difference, edited when the
// differences change or end, and left alone when they are the ones it already lists.
func (l *Lifecycle) ReportDrift(ctx context.Context, ticket string, rep *drift.Report) error {
	body := rep.Summary()
	comments, err := l.Board.Svc.Comments(ctx, l.Board.Client, ticket)
	if err != nil {
		return fmt.Errorf("read the comments of %s: %w", ticket, err)
	}
	id, listed := "", ""
	for _, c := range comments {
		if m := driftMarker.FindStringSubmatch(c.CommentHTML); m != nil {
			id, listed = c.ID, m[1]
		}
	}
	print := rep.Fingerprint()
	if listed == print || (body == "" && (id == "" || rep.Incomplete)) { // an unread design does not prove the drift is gone
		return nil
	}
	if body == "" {
		body = "The Penpot design and the code agree again."
	}
	claim, _ := l.Store.ClaimFor(l.Branch(l.Dir))
	if id == "" {
		return l.post(ctx, ticket, "drift "+print, body, claim)
	}
	if err := l.Board.Svc.UpdateComment(ctx, l.Board.Client, ticket, id, "<p>"+l.commentHTML("drift "+print, body, claim)+"</p>"); err != nil {
		return fmt.Errorf("update the drift comment of %s: %w", ticket, err)
	}
	return nil
}

// CheckDrift compares the design linked to a ticket with the code of the working copy and reports a difference on
// the ticket. The report is nil when the ticket links no design.
func (l *Lifecycle) CheckDrift(ctx context.Context, ref string, compare func(ctx context.Context, dir, ticket string) *drift.Report) (string, *drift.Report, error) {
	_, issue, err := l.Board.Status(ctx, ref)
	if err != nil {
		return "", nil, err
	}
	ticket := canonical(issue, ref)
	rep := compare(ctx, l.Dir, ticket)
	if rep == nil {
		return ticket, nil, nil
	}
	return ticket, rep, l.ReportDrift(ctx, ticket, rep)
}

// driftStage is the design check of a finish. It returns what blocks the ticket: nothing unless the project gates
// on drift and there is some. What could not be read or reported is a note.
func (l *Lifecycle) driftStage(ctx context.Context, c FinishChecks, ticket string, res *FinishResult) string {
	if c.Drift == nil {
		return ""
	}
	rep := c.Drift(ctx, l.Dir, ticket)
	if rep == nil {
		return ""
	}
	if err := l.ReportDrift(ctx, ticket, rep); err != nil {
		res.Notes = append(res.Notes, "the design drift could not be reported: "+err.Error())
	}
	for _, n := range rep.Notes {
		res.Notes = append(res.Notes, "design check: "+n)
	}
	summary := rep.Summary()
	if summary == "" || c.DriftGate {
		return summary
	}
	res.Notes = append(res.Notes, fmt.Sprintf("the code differs from the Penpot design in %d place(s); the drift comment lists them", len(rep.Differences)))
	return ""
}

// driftGate says whether design drift blocks a finish: the `[design] drift_gate` directive, off when it is unset
// or the directives cannot be read.
func driftGate(dir string) bool {
	set, err := directive.Load(dir)
	return err == nil && set.Design.DriftGate
}
