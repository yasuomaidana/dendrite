package ghcli

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// reply is one scripted answer of the executor.
type reply struct {
	out string
	err error
}

// scriptedGH answers each gh call with the next scripted reply and records the calls.
type scriptedGH struct {
	replies []reply
	calls   [][]string
}

func (s *scriptedGH) Execute(_ context.Context, name string, args ...string) (string, error) {
	s.calls = append(s.calls, append([]string{name}, args...))
	if len(s.replies) == 0 {
		return "", errors.New("scriptedGH: no reply left")
	}
	r := s.replies[0]
	s.replies = s.replies[1:]
	return r.out, r.err
}

func (s *scriptedGH) lastCall() string {
	return strings.Join(s.calls[len(s.calls)-1], " ")
}

// newScripted returns a client on a scripted executor whose waits record instead of sleeping.
func newScripted(repo string, replies ...reply) (*Client, *scriptedGH, *[]time.Duration) {
	s := &scriptedGH{replies: replies}
	var waits []time.Duration
	c := &Client{Repo: repo, Exec: s, Wait: func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	}}
	return c, s, &waits
}

func ok(out string) reply { return reply{out: out} }

func fail(msg string) reply { return reply{err: errors.New(msg)} }

// mustFail runs call against a client whose first reply is rep and requires an error.
func mustFail(t *testing.T, rep reply, call func(c *Client) error) {
	t.Helper()
	c, _, _ := newScripted("o/r", rep)
	if err := call(c); err == nil {
		t.Fatalf("reply %+v must make the call fail", rep)
	}
}

// assertCall runs call on a client whose gh answers an empty success and requires the
// exact gh command line want.
func assertCall(t *testing.T, want string, call func(c *Client) error) {
	t.Helper()
	c, s, _ := newScripted("o/r", ok(""))
	if err := call(c); err != nil || s.lastCall() != want {
		t.Fatalf("err=%v call=%q, want %q", err, s.lastCall(), want)
	}
}

// badReplies are the two ways gh can break a call: it fails, or it answers garbage.
var badReplies = []reply{fail("down"), ok("not json")}

func TestNewUsesRealGH(t *testing.T) {
	c := New("o/r")
	if c.Repo != "o/r" || c.Exec == nil || c.Wait == nil {
		t.Fatalf("New left fields unset: %+v", c)
	}
}

func TestSleep(t *testing.T) {
	if err := sleep(context.Background(), time.Millisecond); err != nil {
		t.Fatalf("sleep: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleep(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled sleep = %v, want context.Canceled", err)
	}
}

func TestRunMapsErrors(t *testing.T) {
	cases := []struct {
		name string
		in   error
		want error
	}{
		{"not installed", fmt.Errorf("gh failed: %w", exec.ErrNotFound), ErrNoGH},
		{"not authenticated", errors.New("To get started with GitHub CLI, please run:  gh auth login"), ErrNoAuth},
		{"not logged in", errors.New("You are not logged into any GitHub hosts"), ErrNoAuth},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _, _ := newScripted("o/r", reply{err: tc.in})
			_, err := c.run(context.Background(), "x")
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
	c, _, _ := newScripted("o/r", fail("boom"))
	if _, err := c.run(context.Background(), "x"); err == nil || err.Error() != "boom" {
		t.Fatalf("other error = %v, want boom", err)
	}
}

func TestRepoArgs(t *testing.T) {
	if got := (&Client{}).repoArgs("a"); len(got) != 1 {
		t.Fatalf("no repo: %v", got)
	}
	if got := (&Client{Repo: "o/r"}).repoArgs("a"); strings.Join(got, " ") != "a -R o/r" {
		t.Fatalf("repo: %v", got)
	}
}

func TestAPI(t *testing.T) {
	ctx := context.Background()
	if err := (&Client{}).api(ctx, nil, "GET", "p"); !errors.Is(err, ErrNoRepo) {
		t.Fatalf("no repo = %v", err)
	}
	c, s, _ := newScripted("o/r", ok(`{"a":1}`))
	var v struct{ A int }
	if err := c.api(ctx, &v, "POST", "p", "k=v"); err != nil || v.A != 1 {
		t.Fatalf("decode: %v %+v", err, v)
	}
	if got := s.lastCall(); got != "gh api -X POST repos/o/r/p -f k=v" {
		t.Fatalf("call = %q", got)
	}
	c, _, _ = newScripted("o/r", ok(""))
	if err := c.api(ctx, &v, "GET", "p"); err != nil {
		t.Fatalf("empty body: %v", err)
	}
	for _, bad := range badReplies {
		mustFail(t, bad, func(c *Client) error { return c.api(ctx, &v, "GET", "p") })
	}
}
