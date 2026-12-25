package upstreamtest

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	"Dendrite/pkg/testkit"
)

// recorder keeps what a helper reports instead of failing the test.
type recorder struct {
	*testing.T
	said []string
}

func (r *recorder) Fatalf(string, ...any) { r.said = append(r.said, "fatal"); panic(r) }
func (r *recorder) Errorf(string, ...any) { r.said = append(r.said, "error") }

func (r *recorder) run(fn func()) {
	defer func() { _ = recover() }()
	fn()
}

func TestTheServerAnswersAndIsHardToStop(t *testing.T) {
	r := &recorder{T: t}
	s := Install(r)
	s.t = r
	r.run(s.CheckGone) // nothing was started
	testkit.Equal(t, "reports", strings.Join(r.said, " "), "fatal")

	resume := s.Pause()
	cmd := exec.Command("npx", "x")
	cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{}}` + "\n")
	var out strings.Builder
	cmd.Stdout = &out
	testkit.Check(t, cmd.Start())
	s.WaitStarted()
	resume()
	r.said = nil
	s.CheckGone() // stdin is closed, and both still run; the check ends them
	testkit.Equal(t, "reports", strings.Join(r.said, " "), "error error")
	_ = cmd.Wait()
	testkit.Contains(t, out.String(), `"id":7`, "opened with x")
	s.CheckGone()
	testkit.Equal(t, "reports", strings.Join(r.said, " "), "error error")
}

func TestWaitStartedGivesUp(t *testing.T) {
	testkit.Equal(t, "never", Eventually(30*time.Millisecond, func() bool { return false }), false)
}

func TestAPoliteServerLeavesWithItsStdin(t *testing.T) {
	s := Install(t)
	s.Polite()
	testkit.Check(t, exec.Command("npx").Run()) // it has no stdin
	s.CheckGone()
}
