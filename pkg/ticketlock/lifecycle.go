package ticketlock

import (
	"Dendrite/pkg/featurebranch"
	"context"
	"errors"
	"fmt"
	"html"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"Dendrite/pkg/personalcontext/canvas"
	"Dendrite/pkg/planesvc"
	"Dendrite/pkg/projectid"
	"Dendrite/pkg/tracker"
	"Dendrite/pkg/tracker/plane"
	"Dendrite/pkg/ui/penpot/design"
)

// LiveClaimTTL is how long another session's claim on a ticket is respected without being renewed.
const LiveClaimTTL = 2 * time.Hour

// Board is the Plane project a ticket lives in, reached through the dendrite-plane sidecar.
type Board struct {
	Svc    *planesvc.Service
	Client *plane.Client
}

// Status reads a ticket and its lifecycle state.
func (b Board) Status(ctx context.Context, ref string) (tracker.Status, *plane.PlaneIssue, error) {
	ref = strings.TrimSpace(ref)
	if identN.MatchString(ref) {
		ref = strings.ToUpper(ref) // Plane matches the [IDENT-N] title prefix case-sensitively
	}
	issue, err := b.Svc.GetIssue(ctx, b.Client, ref)
	if err != nil {
		return "", nil, err
	}
	// An unreadable state must never be taken for Backlog: that would let a Done ticket be claimed.
	if issue.StateDetail.Name == "" && issue.StateDetail.Group == "" {
		return "", nil, fmt.Errorf("Plane did not report the workflow state of %s", ref)
	}
	return plane.StatusFor(issue.StateDetail.Group, issue.StateDetail.Name), issue, nil
}

// set moves the ticket to st.
func (b Board) set(ctx context.Context, ref string, st tracker.Status) error {
	_, err := b.Svc.SetStatus(ctx, b.Client, tracker.TicketID(ref), st)
	return err
}

// Lifecycle runs the ticket lifecycle for the session working in Dir: claim, comment, plan, handoff and
// the other transitions. The CLI (`dendrite chronos ...`) and the MCP tools call the same methods.
type Lifecycle struct {
	Board Board
	Store *Store
	Plans PlanStore
	Now   func() time.Time
	// Design gives the Penpot design linked to a ticket, nil when none is; a nil Design means no designs.
	Design func(ctx context.Context, ticket string) *design.Context
	// Dir is the working copy of the session: claims are kept per branch of Dir.
	Dir string
	// Branch and Head describe Dir (seams for tests; the defaults ask git).
	Branch func(dir string) string
	Head   func(dir string) string
}

// NewLifecycle returns a lifecycle for the working copy in dir using the project's state directory and
// Dendrite's home for the plan store.
func NewLifecycle(board Board, dir string) *Lifecycle {
	home, _ := projectid.HomeDir()
	return &Lifecycle{
		Board: board, Store: NewStore(), Plans: PlanStore{Dir: filepath.Join(home, "engram", "plans")},
		Now: time.Now, Dir: dir, Design: canvas.TicketDesign,
		Branch: func(d string) string { b, _ := gitOut(d, "symbolic-ref", "--short", "HEAD"); return b },
		Head:   func(d string) string { h, _ := gitOut(d, "rev-parse", "--short", "HEAD"); return h },
	}
}

// ClaimOptions say who claims.
type ClaimOptions struct {
	Agent string
	Tier  string
	// Steal takes the ticket over from another live session.
	Steal bool
}

// ClaimResult is what a claim returns: the ticket now In Progress and, when one exists, its plan.
type ClaimResult struct {
	Ticket    string `json:"ticket"`
	State     string `json:"state"`
	Branch    string `json:"branch"`
	SessionID string `json:"session_id"`
	Plan      *Plan  `json:"plan,omitempty"`
}

var ticketID = regexp.MustCompile(`^\[([A-Za-z0-9]+-\d+)\]`)

// canonical is the IDENT-N of an issue, from its title; the reference itself when the title has none.
func canonical(issue *plane.PlaneIssue, ref string) string {
	if m := ticketID.FindStringSubmatch(strings.TrimSpace(issue.Name)); m != nil {
		return strings.ToUpper(m[1])
	}
	return strings.ToUpper(strings.TrimSpace(ref))
}

// Claim takes a ticket for this session: it must be in a state that allows work, not held by another live
// session, and it ends In Progress, assigned to the API key's user and labelled agent:/tier:. The claim is
// recorded for the branch checked out in Dir, which is what unlocks edits there.
func (l *Lifecycle) Claim(ctx context.Context, ref string, o ClaimOptions) (ClaimResult, error) {
	t, err := l.claimable(ctx, ref, o)
	if err != nil {
		return ClaimResult{}, err
	}
	tok, ok := l.Store.LatestToken(t.now)
	if !ok {
		if tok, err = l.Store.MintToken(TokenOptions{Agent: o.Agent, ModelTier: o.Tier, Worktree: l.Dir}, t.now); err != nil {
			return ClaimResult{}, err
		}
	}
	agent, tier := firstNonEmpty(o.Agent, tok.Agent), firstNonEmpty(o.Tier, tok.ModelTier)
	if err := l.takeTicket(ctx, t, agent, tier, o); err != nil {
		return ClaimResult{}, err
	}
	claim := Claim{Ticket: t.ticket, SessionID: tok.SessionID, Agent: agent, ModelTier: tier, Branch: t.branch, Worktree: l.Dir,
		ClaimedAt: t.now, PlaneState: tracker.StatusInProgress, CheckedAt: t.now}
	if err := l.Store.WriteClaim(claim); err != nil {
		return ClaimResult{}, err
	}
	if err := l.post(ctx, t.ticket, "claim", fmt.Sprintf("Claimed by %s (session %s, tier %s) on branch %s.", agent, tok.SessionID, firstNonEmpty(tier, "-"), t.branch), claim); err != nil {
		return ClaimResult{}, err
	}
	return l.claimResult(ctx, claim), nil
}

// claimTarget is a ticket that passed the checks of a claim.
type claimTarget struct {
	ticket, branch string
	state          tracker.Status
	now            time.Time
}

// claimable checks that ref can be claimed from Dir: a state that allows work, not owned by AGY against a Claude
// claim, a git branch that belongs to it and no other live session holding it.
func (l *Lifecycle) claimable(ctx context.Context, ref string, o ClaimOptions) (claimTarget, error) {
	if strings.TrimSpace(ref) == "" {
		return claimTarget{}, errors.New("a ticket is required")
	}
	st, issue, err := l.Board.Status(ctx, ref)
	if err != nil {
		return claimTarget{}, err
	}
	ticket := canonical(issue, ref)
	if _, hint := Allowed(st, ModeStart, ticket); hint != "" {
		return claimTarget{}, fmt.Errorf("cannot claim %s, it is %s: %s", ticket, tracker.StatusDisplayName(st), hint)
	}
	if err := l.refuseAGYOwned(ctx, ticket, o); err != nil {
		return claimTarget{}, err
	}
	branch := l.Branch(l.Dir)
	if branch == "" {
		return claimTarget{}, fmt.Errorf("%s is not a git working copy, so there is no branch to claim for", l.Dir)
	}
	if want, ok := TicketOfBranch(branch); ok && !strings.EqualFold(want, ticket) {
		return claimTarget{}, fmt.Errorf("branch %s belongs to %s, not %s: work on %s in its own copy (`dendrite work new %s`)", branch, want, ticket, ticket, ticket)
	}
	now := l.Now()
	if err := l.refuseOtherSession(ticket, branch, now, o.Steal); err != nil {
		return claimTarget{}, err
	}
	return claimTarget{ticket: ticket, branch: branch, state: st, now: now}, nil
}

// takeTicket moves the ticket to In Progress, assigns it to the API key's user and labels it agent:/tier:.
func (l *Lifecycle) takeTicket(ctx context.Context, t claimTarget, agent, tier string, o ClaimOptions) error {
	if t.state != tracker.StatusInProgress {
		if err := l.Board.set(ctx, t.ticket, tracker.StatusInProgress); err != nil {
			return fmt.Errorf("start %s: %w", t.ticket, err)
		}
	}
	me, err := l.Board.Svc.Me(ctx, l.Board.Client)
	if err != nil {
		return fmt.Errorf("find the Plane user to assign: %w", err)
	}
	if _, err := l.Board.Svc.UpdateIssue(ctx, l.Board.Client, t.ticket, plane.UpdateIssueRequest{Assignees: []string{me.ID}}); err != nil {
		return fmt.Errorf("assign %s: %w", t.ticket, err)
	}
	labels := []string{"agent:" + agent}
	if tier != "" {
		labels = append(labels, "tier:"+tier)
	}
	if _, _, err := l.Board.Svc.PatchLabels(ctx, l.Board.Client, t.ticket, labels, claimRemovals(o)); err != nil {
		return fmt.Errorf("label %s: %w", t.ticket, err)
	}
	return nil
}

// claimResult is what a recorded claim returns: the ticket In Progress and its plan, when one exists. Decisions
// answered before the claim are adopted onto the ticket.
func (l *Lifecycle) claimResult(ctx context.Context, c Claim) ClaimResult {
	res := ClaimResult{Ticket: c.Ticket, State: tracker.StatusDisplayName(tracker.StatusInProgress), Branch: c.Branch, SessionID: c.SessionID}
	p, err := l.GetPlan(ctx, c.Ticket)
	if err != nil {
		p, err = l.adoptUnclaimedPlan(ctx, c.Ticket, c.ClaimedAt)
	}
	if err == nil {
		res.Plan = &p
	}
	l.adoptPendingDecisions(ctx, c.Ticket, c.ClaimedAt)
	return res
}

// NeedsInputLabel marks a ticket the session-end hook blocked; a new claim clears it.
const NeedsInputLabel = "needs-input"

// UnclaimedPlanTTL is how long a plan made before any claim waits to be adopted by the next claim.
const UnclaimedPlanTTL = 6 * time.Hour

// adoptUnclaimedPlan attaches the newest plan this repository saved while nothing was claimed to the ticket that
// has none, so a plan made before the claim is not lost. Without one it returns ErrNoPlan.
func (l *Lifecycle) adoptUnclaimedPlan(ctx context.Context, ticket string, now time.Time) (Plan, error) {
	p, ok := l.Plans.TakeUnclaimed(repoScope(l.Dir), now.Add(-UnclaimedPlanTTL))
	if !ok {
		return Plan{}, ErrNoPlan
	}
	return l.UploadPlan(ctx, ticket, p.Markdown)
}

// CommentClaimed posts a comment on the ticket the working copy has claimed. A copy with no claim has no
// ticket to comment on, which is not an error: ticket is empty and nothing is posted.
func (l *Lifecycle) CommentClaimed(ctx context.Context, kind, body string) (ticket string, err error) {
	claim, cErr := l.Store.ClaimFor(l.Branch(l.Dir))
	if cErr != nil {
		return "", nil
	}
	return claim.Ticket, l.Comment(ctx, claim.Ticket, kind, body)
}

// refuseOtherSession fails when a different branch holds a live claim on the ticket, unless steal is set,
// in which case those claims are released.
func (l *Lifecycle) refuseOtherSession(ticket, branch string, now time.Time, steal bool) error {
	for _, c := range l.Store.ClaimsOf(ticket) {
		if c.Branch == branch || (now.Sub(c.ClaimedAt) > LiveClaimTTL && now.Sub(c.CheckedAt) > LiveClaimTTL) {
			continue
		}
		if !steal {
			return fmt.Errorf("%s is claimed by %s (session %s) on branch %s since %s; pass --steal to take it over",
				ticket, firstNonEmpty(c.Agent, "another agent"), c.SessionID, c.Branch, c.ClaimedAt.Format(time.RFC3339))
		}
		if err := l.Store.ReleaseClaim(c.Branch); err != nil {
			return err
		}
	}
	return nil
}

// CommentKinds are the kinds `Comment` accepts.
var CommentKinds = []string{"progress", "milestone", "note", "handoff", "decision"}

// Comment posts a structured comment on the ticket: a visible [dendrite:<kind>] marker, the text, and a
// footer naming the session, agent, tier, branch and commit.
func (l *Lifecycle) Comment(ctx context.Context, ticket, kind, body string) error {
	valid := false
	for _, k := range CommentKinds {
		valid = valid || k == kind
	}
	if !valid {
		return fmt.Errorf("unknown comment kind %q (use %s)", kind, strings.Join(CommentKinds, ", "))
	}
	if strings.TrimSpace(body) == "" {
		return errors.New("a comment needs text")
	}
	claim, _ := l.Store.ClaimFor(l.Branch(l.Dir))
	return l.post(ctx, ticket, kind, body, claim)
}

// post writes one marker comment. The sidecar wraps the text in a paragraph and does not escape it.
func (l *Lifecycle) post(ctx context.Context, ticket, kind, body string, c Claim) error {
	if err := l.Board.Svc.Comment(ctx, l.Board.Client, ticket, l.commentHTML(kind, body, c)); err != nil {
		return fmt.Errorf("comment on %s: %w", ticket, err)
	}
	return nil
}

var keptMarker = regexp.MustCompile(`^\s*(?:<[^>]*>\s*)*\[dendrite:([a-z]+) ([0-9a-f]+)\]`)

// KeptComment finds the comment of a kind that KeepComment keeps on a ticket, and its mark and its text; all are empty
// when there is none.
func (l *Lifecycle) KeptComment(ctx context.Context, ticket, kind string) (id, mark, text string, err error) {
	comments, err := l.Board.Svc.Comments(ctx, l.Board.Client, ticket)
	if err != nil {
		return "", "", "", fmt.Errorf("read the comments of %s: %w", ticket, err)
	}
	for _, c := range comments {
		// Only tags may come before the marker: a comment that quotes one is somebody else's.
		if m := keptMarker.FindStringSubmatch(c.CommentHTML); m != nil && m[1] == kind {
			id, mark, text = c.ID, m[2], plainText(c.CommentHTML)
		}
	}
	return id, mark, text, nil
}

// KeepComment replaces the comment id of a ticket, or adds one when id is empty. The mark says what the comment
// holds, so a caller can tell whether it has to change.
func (l *Lifecycle) KeepComment(ctx context.Context, ticket, id, kind, mark, body string) error {
	claim, _ := l.Store.ClaimFor(l.Branch(l.Dir))
	if id == "" {
		return l.post(ctx, ticket, kind+" "+mark, body, claim)
	}
	if err := l.Board.Svc.UpdateComment(ctx, l.Board.Client, ticket, id, "<p>"+l.commentHTML(kind+" "+mark, body, claim)+"</p>"); err != nil {
		return fmt.Errorf("update the %s comment of %s: %w", kind, ticket, err)
	}
	return nil
}

// commentHTML is a marker comment without the paragraph around it.
func (l *Lifecycle) commentHTML(kind, body string, c Claim) string {
	return "[dendrite:" + kind + "] " + strings.ReplaceAll(html.EscapeString(strings.TrimSpace(body)), "\n", "<br>") +
		"<br><sub>" + html.EscapeString(l.footer(c)) + "</sub>"
}

func (l *Lifecycle) footer(c Claim) string {
	parts := []string{"session " + firstNonEmpty(c.SessionID, "-"), "agent " + firstNonEmpty(c.Agent, "-"), "tier " + firstNonEmpty(c.ModelTier, "-"), "branch " + firstNonEmpty(c.Branch, l.Branch(l.Dir), "-")}
	if h := l.Head(l.Dir); h != "" {
		parts = append(parts, "commit "+h)
	}
	return strings.Join(parts, " · ")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// namePrefix splits a Plane title "[DEN-840] Roadmap" into its ticket id and the rest.
var namePrefix = regexp.MustCompile(`^\[([A-Za-z][A-Za-z0-9]*-\d+)\]\s*(.*)$`)

// Parent reports the parent ticket of ref, if it has one. It makes a Board a featurebranch.Source.
func (b Board) Parent(ctx context.Context, ref string) (featurebranch.Ticket, bool, error) {
	_, issue, err := b.Status(ctx, ref)
	if err != nil {
		return featurebranch.Ticket{}, false, err
	}
	if issue.Parent == nil || *issue.Parent == "" {
		return featurebranch.Ticket{}, false, nil
	}
	parent, err := b.Svc.GetIssue(ctx, b.Client, *issue.Parent)
	if err != nil {
		return featurebranch.Ticket{}, false, err
	}
	m := namePrefix.FindStringSubmatch(parent.Name)
	if m == nil {
		return featurebranch.Ticket{}, false, fmt.Errorf("the parent of %s (%q) has no [ID] prefix in its title", ref, parent.Name)
	}
	return featurebranch.Ticket{ID: strings.ToUpper(m[1]), Title: m[2]}, true, nil
}

// Title is the title of ref without its [ID] prefix. It makes a Board a featurebranch.Titled, so a ticket's
// branch carries a readable name.
func (b Board) Title(ctx context.Context, ref string) (string, error) {
	_, issue, err := b.Status(ctx, ref)
	if err != nil {
		return "", err
	}
	if m := namePrefix.FindStringSubmatch(issue.Name); m != nil {
		return m[2], nil
	}
	return issue.Name, nil
}
