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
	for _, bad := range badReplies {
		mustFail(t, bad, func(c *Client) error {
			_, err := c.ListRuns(ctx, "w.yml", "", 5)
			return err
		})
	}
}

const (
	otherRuns = `[{"databaseId":1,"displayTitle":"offload DEN-1 other"}]`
	myRuns    = "[" + runJSON + "]"
)

func TestFindRunFound(t *testing.T) {
	cases := []struct {
		name      string
		replies   []reply
		wantWaits int
	}{
		{"first poll", []reply{ok(myRuns)}, 0},
		{"second poll", []reply{ok(otherRuns), ok(myRuns)}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _, waits := newScripted("o/r", tc.replies...)
			r, err := c.FindRun(context.Background(), "w.yml", "abc", 3, time.Second)
			if err != nil || r.ID != 42 || len(*waits) != tc.wantWaits {
				t.Fatalf("run=%+v err=%v waits=%v", r, err, *waits)
			}
		})
	}
}

func TestFindRunFailures(t *testing.T) {
	cancelled := func(context.Context, time.Duration) error { return context.Canceled }
	cases := []struct {
		name     string
		replies  []reply
		attempts int
		wait     func(context.Context, time.Duration) error
		want     error
		wantWait int
	}{
		{"never found", []reply{ok(otherRuns), ok(otherRuns)}, 2, nil, ErrRunNotFound, 1},
		{"zero attempts", nil, 0, nil, ErrRunNotFound, 0},
		{"wait cancelled", []reply{ok(otherRuns)}, 2, cancelled, context.Canceled, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _, waits := newScripted("o/r", tc.replies...)
			if tc.wait != nil {
				c.Wait = tc.wait
			}
			_, err := c.FindRun(context.Background(), "w.yml", "abc", tc.attempts, time.Second)
			if !errors.Is(err, tc.want) || len(*waits) != tc.wantWait {
				t.Fatalf("err=%v waits=%v", err, *waits)
			}
		})
	}
	c, _, _ := newScripted("o/r", fail("down"))
	if _, err := c.FindRun(context.Background(), "w.yml", "abc", 2, time.Second); err == nil || errors.Is(err, ErrRunNotFound) {
		t.Fatalf("a list error must not read as not-found: %v", err)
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
	for _, bad := range badReplies {
		mustFail(t, bad, func(c *Client) error {
			_, err := c.RunView(ctx, 1)
			return err
		})
	}
}

func TestRunCancel(t *testing.T) {
	assertCall(t, "gh run cancel 7 -R o/r", func(c *Client) error {
		return c.RunCancel(context.Background(), 7)
	})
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
	mustFail(t, fail("down"), func(c *Client) error {
		_, err := c.RunFailedLog(ctx, 1, 5)
		return err
	})
}
