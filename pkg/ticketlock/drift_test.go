package ticketlock

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Dendrite/pkg/directive"
	"Dendrite/pkg/fsutil/fsutiltest"
	"Dendrite/pkg/personalcontext/canvas"
	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ui/penpot/design"
	"Dendrite/pkg/ui/penpot/drift"
)

func driftOf(code string) *drift.Report {
	return &drift.Report{Differences: []drift.Difference{{Kind: "token", Name: "color.primary", Design: "#3366FF", Code: code}}}
}

// driftComments are the drift comments of DEN-377.
func driftComments(s *session) []string {
	var out []string
	for _, text := range s.board.Texts("DEN-377") {
		if strings.HasPrefix(text, "[dendrite:drift ") {
			out = append(out, text)
		}
	}
	return out
}

func TestReportDriftKeepsOneComment(t *testing.T) {
	s := newSession(t, map[string]string{"DEN-377": "In Progress"})
	agree, unread := &drift.Report{}, &drift.Report{Incomplete: true, Notes: []string{"Penpot is down"}}
	for _, step := range []struct {
		name string
		rep  *drift.Report
		want string // in the one drift comment; empty for no comment
	}{
		{"no drift, no comment", agree, ""},
		{"nothing read, no comment", unread, ""},
		{"the first drift", driftOf("#ff0000 (a.css)"), "- token color.primary: design #3366FF, code #ff0000 (a.css)"},
		{"the same drift", driftOf("#ff0000 (a.css)"), "code #ff0000 (a.css)"},
		{"another drift", driftOf("<b>"), "code <b>"},
		{"an unread design proves nothing", unread, "code <b>"},
		{"the drift is gone", agree, "agree again"},
		{"still gone", agree, "agree again"},
		{"the drift is back", driftOf("#000 (a.css)"), "code #000"},
	} {
		before := strings.Join(driftComments(s), "\n")
		if err := s.ReportDrift(context.Background(), "DEN-377", step.rep); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		got := driftComments(s)
		if step.want == "" && len(got) == 0 {
			continue
		}
		if len(got) != 1 || !strings.Contains(got[0], step.want) {
			t.Errorf("%s: comments = %q, want one with %q", step.name, got, step.want)
		}
		if step.name == "the same drift" && got[0] != before {
			t.Errorf("the same drift changed the comment: %q", got[0])
		}
	}
	for _, c := range s.board.Comments("DEN-377") {
		if strings.Contains(c.HTML, "<b>") {
			t.Errorf("the text of a design is not escaped: %s", c.HTML)
		}
	}
}

func TestReportDriftSaysWhatFails(t *testing.T) {
	ctx := context.Background()
	s := newSession(t, map[string]string{"DEN-377": "In Progress"})
	testkit.Check(t, s.ReportDrift(ctx, "DEN-377", driftOf("1")))
	s.board.Fail("comments/", 1) // the comments can be read, not edited
	if err := s.ReportDrift(ctx, "DEN-377", driftOf("2")); err == nil || !strings.Contains(err.Error(), "update the drift comment of DEN-377") {
		t.Errorf("edit: %v", err)
	}
	s.board.Fail("comments/", 0)
	if err := s.ReportDrift(ctx, "DEN-377", driftOf("2")); err == nil || !strings.Contains(err.Error(), "read the comments of DEN-377") {
		t.Errorf("read: %v", err)
	}
}

func TestCheckDrift(t *testing.T) {
	ctx := context.Background()
	s := newSession(t, map[string]string{"DEN-377": "In Progress"})
	compare := func(rep *drift.Report) func(context.Context, string, string) *drift.Report {
		return func(_ context.Context, dir, ticket string) *drift.Report {
			if dir != s.Dir || ticket != "DEN-377" {
				t.Errorf("compared %s for %s", dir, ticket)
			}
			return rep
		}
	}
	if ticket, rep, err := s.CheckDrift(ctx, "den-377", compare(nil)); ticket != "DEN-377" || rep != nil || err != nil {
		t.Errorf("nothing linked: %s, %+v, %v", ticket, rep, err)
	}
	if _, rep, err := s.CheckDrift(ctx, "DEN-377", compare(driftOf("1"))); rep == nil || err != nil || len(driftComments(s)) != 1 {
		t.Errorf("drift: %+v, %v, %v", rep, err, driftComments(s))
	}
	if _, _, err := s.CheckDrift(ctx, "DEN-999", compare(nil)); err == nil {
		t.Error("an unknown ticket was checked")
	}
}

func TestFinishIsBlockedByDriftOnlyWhenTheDirectiveIsOn(t *testing.T) {
	unread := &drift.Report{Incomplete: true, Notes: []string{"Penpot design not read: refused"}}
	for name, c := range map[string]struct {
		rep   *drift.Report
		gate  bool
		state string
		note  string
	}{
		"drift, gate off":         {driftOf("#000"), false, "Done", "differs from the Penpot design in 1 place(s)"},
		"drift, gate on":          {driftOf("#000"), true, "Blocked", ""},
		"no drift, gate on":       {&drift.Report{}, true, "Done", ""},
		"Penpot is down, gate on": {unread, true, "Done", "design check: Penpot design not read: refused"},
		"nothing linked, gate on": {nil, true, "Done", ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := newFinishRig(t, "To Do", twoCriteria)
			r.checks.Drift = func(context.Context, string, string) *drift.Report { return c.rep }
			r.checks.DriftGate = c.gate
			res, err := r.finish()
			if err != nil || res.State != c.state || !strings.Contains(strings.Join(res.Notes, "\n"), c.note) {
				t.Fatalf("%+v, %v", res, err)
			}
			if c.state == "Blocked" && !strings.Contains(r.lastComment(), "token color.primary: design #3366FF, code #000") {
				t.Errorf("the handoff must name the drift: %q", r.lastComment())
			}
		})
	}
}

func TestFinishGoesOnWhenTheDriftCannotBeReported(t *testing.T) {
	r := newFinishRig(t, "To Do", twoCriteria)
	r.checks.Drift = func(context.Context, string, string) *drift.Report {
		r.board.Fail("comments/", 0)
		return driftOf("1")
	}
	var res FinishResult
	if r.driftStage(context.Background(), r.checks, "DEN-377", &res); len(res.Notes) != 2 || !strings.Contains(res.Notes[0], "could not be reported") {
		t.Errorf("notes = %q", res.Notes)
	}
}

func TestDriftGateFollowsTheDirective(t *testing.T) {
	for text, want := range map[string]bool{"": false, "[design]\ndrift_gate = true\n": true, "[design]\ndrift_gate = false\n": false, "{broken": false} {
		dir := t.TempDir()
		if text != "" {
			fsutiltest.WriteFile(t, dir, directive.Path, text)
		}
		if checks := DefaultFinishChecks(dir); checks.DriftGate != want || checks.Drift == nil {
			t.Errorf("%q: gate = %v", text, checks.DriftGate)
		}
	}
}

func TestDesignDriftReadsTheLinksOfTheTicket(t *testing.T) {
	ctx, state := context.Background(), t.TempDir()
	t.Setenv("DENDRITE_STATE_DIR", state)
	t.Setenv("PENPOT_ACCESS_TOKEN", "")
	if rep := DesignDrift(ctx, t.TempDir(), "DEN-1"); rep != nil {
		t.Errorf("nothing linked: %+v", rep)
	}
	testkit.Check(t, canvas.NewPenpotUIBridge(nil, "").LinkFrame("DEN-1", design.Link{FileID: "f"}))
	if rep := DesignDrift(ctx, t.TempDir(), "DEN-1"); rep == nil || !strings.Contains(rep.Notes[0], "PENPOT_ACCESS_TOKEN is empty") {
		t.Errorf("no token: %+v", rep)
	}
	testkit.Check(t, os.WriteFile(filepath.Join(state, "canvas_relations.json"), []byte("{broken"), 0o600))
	if rep := DesignDrift(ctx, t.TempDir(), "DEN-1"); rep == nil || !rep.Incomplete || !strings.Contains(rep.Notes[0], "links not read") {
		t.Errorf("damaged store: %+v", rep)
	}
}
