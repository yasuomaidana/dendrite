package ghcli

import (
	"context"
	"errors"
	"testing"
)

const runnersJSON = `{"total_count":1,"runners":[{"id":9,"name":"dendrite-mac","status":"online","busy":true,"labels":[{"name":"self-hosted"},{"name":"dendrite"}]}]}`

func TestRunners(t *testing.T) {
	ctx := context.Background()
	c, s, _ := newScripted("o/r", ok(runnersJSON))
	got, err := c.Runners(ctx)
	if err != nil || len(got) != 1 {
		t.Fatalf("runners: %+v %v", got, err)
	}
	r := got[0]
	if r.ID != 9 || !r.Online() || !r.Busy || !r.HasLabel("dendrite") || r.HasLabel("gpu") {
		t.Fatalf("decoded wrongly: %+v", r)
	}
	if want := "gh api -X GET repos/o/r/actions/runners?per_page=100"; s.lastCall() != want {
		t.Fatalf("call = %q", s.lastCall())
	}
	c, _, _ = newScripted("o/r", fail("down"))
	if _, err := c.Runners(ctx); err == nil {
		t.Fatal("exec error must surface")
	}
}

func TestRunnerOffline(t *testing.T) {
	if (Runner{Status: "offline"}).Online() {
		t.Fatal("offline runner reported online")
	}
}

func TestDeleteRunner(t *testing.T) {
	c, s, _ := newScripted("o/r", ok(""))
	if err := c.DeleteRunner(context.Background(), 9); err != nil || s.lastCall() != "gh api -X DELETE repos/o/r/actions/runners/9" {
		t.Fatalf("delete: %v %q", err, s.lastCall())
	}
}

func TestTokens(t *testing.T) {
	ctx := context.Background()
	c, s, _ := newScripted("o/r", ok(`{"token":"T1"}`), ok(`{"token":"T2"}`))
	if tok, err := c.RegistrationToken(ctx); err != nil || tok != "T1" {
		t.Fatalf("registration: %q %v", tok, err)
	}
	if tok, err := c.RemoveToken(ctx); err != nil || tok != "T2" {
		t.Fatalf("remove: %q %v", tok, err)
	}
	if want := "gh api -X POST repos/o/r/actions/runners/remove-token"; s.lastCall() != want {
		t.Fatalf("call = %q", s.lastCall())
	}
	c, _, _ = newScripted("o/r", ok(`{"token":""}`))
	if _, err := c.RegistrationToken(ctx); !errors.Is(err, ErrEmptyToken) {
		t.Fatalf("empty token = %v", err)
	}
	c, _, _ = newScripted("o/r", fail("down"))
	if _, err := c.RemoveToken(ctx); err == nil {
		t.Fatal("exec error must surface")
	}
}

func TestForkApproval(t *testing.T) {
	ctx := context.Background()
	c, _, _ := newScripted("o/r", ok(`{"approval_policy":"first_time_contributors"}`))
	if p, err := c.ForkApproval(ctx); err != nil || p != ApprovalNewOnly {
		t.Fatalf("get: %q %v", p, err)
	}
	c, _, _ = newScripted("o/r", fail("down"))
	if _, err := c.ForkApproval(ctx); err == nil {
		t.Fatal("exec error must surface")
	}
	c, s, _ := newScripted("o/r", ok(""))
	if err := c.SetForkApproval(ctx, ApprovalAllExternal); err != nil {
		t.Fatal(err)
	}
	want := "gh api -X PUT repos/o/r/actions/permissions/fork-pr-contributor-approval -f approval_policy=all_external_contributors"
	if s.lastCall() != want {
		t.Fatalf("call = %q", s.lastCall())
	}
}

func TestEnsureStrictForkApproval(t *testing.T) {
	ctx := context.Background()
	c, s, _ := newScripted("o/r", ok(`{"approval_policy":"first_time_contributors"}`), ok(""))
	if changed, err := c.EnsureStrictForkApproval(ctx); err != nil || !changed || len(s.calls) != 2 {
		t.Fatalf("weak policy: changed=%v err=%v calls=%d", changed, err, len(s.calls))
	}
	c, s, _ = newScripted("o/r", ok(`{"approval_policy":"all_external_contributors"}`))
	if changed, err := c.EnsureStrictForkApproval(ctx); err != nil || changed || len(s.calls) != 1 {
		t.Fatalf("strict policy: changed=%v err=%v calls=%d", changed, err, len(s.calls))
	}
	c, _, _ = newScripted("o/r", fail("down"))
	if _, err := c.EnsureStrictForkApproval(ctx); err == nil {
		t.Fatal("exec error must surface")
	}
}
