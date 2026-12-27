package upstreamtest

import (
	"os"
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
	testkit.Contains(t, out.String(), `"id":7`, "opened with npx x")
	s.CheckGone()
	testkit.Equal(t, "reports", strings.Join(r.said, " "), "error error")
}

func TestWaitStartedGivesUp(t *testing.T) {
	testkit.Equal(t, "never", Eventually(30*time.Millisecond, func() bool { return false }), false)
}

func TestAPoliteServerLeavesWithItsStdin(t *testing.T) {
	s := Install(t)
	s.Polite()
	cmd := exec.Command("npx") // it has no stdin
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "ONLY=the value is not kept"}
	testkit.Check(t, cmd.Run())
	testkit.Contains(t, s.Environment(), "\nPATH\n", "\nONLY\n")
	testkit.NotContains(t, s.Environment(), "the value", "HOME")
	s.CheckGone()
}
