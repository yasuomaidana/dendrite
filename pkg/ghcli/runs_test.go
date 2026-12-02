package ghcli

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const runJSON = `{"databaseId":42,"status":"completed","conclusion":"success","displayTitle":"offload DEN-1 abc","url":"https://x/42","headSha":"deadbeef"}`

func TestRunState(t *testing.T) {
	cases := []struct {
		run         Run
		done, green bool
	}{
		{Run{Status: "queued"}, false, false},
		{Run{Status: "completed", Conclusion: "failure"}, true, false},
		{Run{Status: "completed", Conclusion: "success"}, true, true},
	}
	for _, tc := range cases {
		if tc.run.Done() != tc.done || tc.run.Succeeded() != tc.green {
			t.Errorf("%+v: done=%v succeeded=%v", tc.run, tc.run.Done(), tc.run.Succeeded())
		}
	}
}

func TestWorkflowRunSortsInputs(t *testing.T) {
	c, s, _ := newScripted("o/r", ok(""))
	err := c.WorkflowRun(context.Background(), "offload.yml", "feat", map[string]string{"ticket": "DEN-1", "dispatch_id": "abc"})
	if err != nil {
		t.Fatal(err)
	}
	want := "gh workflow run offload.yml --ref feat -f dispatch_id=abc -f ticket=DEN-1 -R o/r"
	if got := s.lastCall(); got != want {
		t.Fatalf("call = %q, want %q", got, want)
	}
}

func TestWorkflowRunError(t *testing.T) {
	c, _, _ := newScripted("", fail("rejected"))
	if err := c.WorkflowRun(context.Background(), "w.yml", "main", nil); err == nil {
		t.Fatal("dispatch error must surface")
	}
}

func TestListRuns(t *testing.T) {
	ctx := context.Background()
	c, s, _ := newScripted("o/r", ok("["+runJSON+"]"))
	runs, err := c.ListRuns(ctx, "w.yml", "workflow_dispatch", 5)
	if err != nil || len(runs) != 1 || runs[0].ID != 42 {
		t.Fatalf("runs = %+v, err = %v", runs, err)
	}
	if !strings.Contains(s.lastCall(), "--event workflow_dispatch") {
		t.Fatalf("event filter missing: %s", s.lastCall())
	}
	c, s, _ = newScripted("o/r", ok("[]"))
	if _, err := c.ListRuns(ctx, "w.yml", "", 5); err != nil || strings.Contains(s.lastCall(), "--event") {
		t.Fatalf("empty event must not filter: %v %s", err, s.lastCall())
	}
	c, _, _ = newScripted("o/r", fail("down"))
	if _, err := c.ListRuns(ctx, "w.yml", "", 5); err == nil {
		t.Fatal("exec error must surface")
	}
	c, _, _ = newScripted("o/r", ok("{"))
	if _, err := c.ListRuns(ctx, "w.yml", "", 5); err == nil {
		t.Fatal("bad json must surface")
	}
}

func TestFindRun(t *testing.T) {
	ctx := context.Background()
	other := `[{"databaseId":1,"displayTitle":"offload DEN-1 other"}]`
	mine := "[" + runJSON + "]"

	c, _, waits := newScripted("o/r", ok(mine))
	if r, err := c.FindRun(ctx, "w.yml", "abc", 3, time.Second); err != nil || r.ID != 42 || len(*waits) != 0 {
		t.Fatalf("first try: %+v %v waits=%v", r, err, *waits)
	}

	c, _, waits = newScripted("o/r", ok(other), ok(mine))
	if r, err := c.FindRun(ctx, "w.yml", "abc", 3, time.Second); err != nil || r.ID != 42 || len(*waits) != 1 {
		t.Fatalf("second try: %+v %v waits=%v", r, err, *waits)
	}

	c, _, waits = newScripted("o/r", ok(other), ok(other))
	if _, err := c.FindRun(ctx, "w.yml", "abc", 2, time.Second); !errors.Is(err, ErrRunNotFound) || len(*waits) != 1 {
		t.Fatalf("never found: %v waits=%v", err, *waits)
	}

	c, _, _ = newScripted("o/r")
	if _, err := c.FindRun(ctx, "w.yml", "abc", 0, time.Second); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("zero attempts = %v", err)
	}

	c, _, _ = newScripted("o/r", fail("down"))
	if _, err := c.FindRun(ctx, "w.yml", "abc", 2, time.Second); err == nil || errors.Is(err, ErrRunNotFound) {
		t.Fatalf("list error = %v", err)
	}

	c, _, _ = newScripted("o/r", ok(other))
	c.Wait = func(context.Context, time.Duration) error { return context.Canceled }
	if _, err := c.FindRun(ctx, "w.yml", "abc", 2, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("wait error = %v", err)
	}
}

func TestRunView(t *testing.T) {
	ctx := context.Background()
	c, s, _ := newScripted("o/r", ok(runJSON))
	r, err := c.RunView(ctx, 42)
	if err != nil || !r.Succeeded() || r.HeadSHA != "deadbeef" {
		t.Fatalf("view: %+v %v", r, err)
	}
	if !strings.HasPrefix(s.lastCall(), "gh run view 42 --json") {
		t.Fatalf("call = %s", s.lastCall())
	}
	c, _, _ = newScripted("o/r", fail("down"))
	if _, err := c.RunView(ctx, 1); err == nil {
		t.Fatal("exec error must surface")
	}
	c, _, _ = newScripted("o/r", ok("x"))
	if _, err := c.RunView(ctx, 1); err == nil {
		t.Fatal("bad json must surface")
	}
}

func TestRunCancel(t *testing.T) {
	c, s, _ := newScripted("o/r", ok(""))
	if err := c.RunCancel(context.Background(), 7); err != nil || s.lastCall() != "gh run cancel 7 -R o/r" {
		t.Fatalf("cancel: %v %q", err, s.lastCall())
	}
}

func TestRunFailedLogTail(t *testing.T) {
	ctx := context.Background()
	log := "a\nb\nc\nd"
	cases := []struct {
		tail int
		want string
	}{{0, log}, {2, "c\nd"}, {10, log}}
	for _, tc := range cases {
		c, _, _ := newScripted("o/r", ok(log))
		got, err := c.RunFailedLog(ctx, 1, tc.tail)
		if err != nil || got != tc.want {
			t.Errorf("tail %d = %q (%v), want %q", tc.tail, got, err, tc.want)
		}
	}
	c, _, _ := newScripted("o/r", fail("down"))
	if _, err := c.RunFailedLog(ctx, 1, 5); err == nil {
		t.Fatal("exec error must surface")
	}
}
