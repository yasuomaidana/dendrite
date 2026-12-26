package agentjobs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// agent.log must fill while agy runs, not when it ends, and agy must be told where to write its own log.
func TestRunAgyStreamsOutputToAgentLogWhileRunning(t *testing.T) {
	ledger := NewLedger(t.TempDir())
	d := NewDispatcher(ledger)
	argsFile := filepath.Join(t.TempDir(), "args")
	d.AgyPath = installExecutableScript(t, t.TempDir(), "agy", `echo "$@" > `+argsFile+`
echo "first line"
echo "warning on stderr" >&2
sleep 1
echo '{"conversation_id":"conv-live-1","status":"SUCCESS"}'
`)
	job := &Job{ID: "DEN-LIVE-1", Ticket: "DEN-LIVE", Agent: "agy", Model: "m", Worktree: t.TempDir()}
	_ = os.MkdirAll(ledger.JobDir(job.ID), 0o755)

	type result struct {
		conv string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		_, _, _, conv, err := d.runAgy(context.Background(), job, "prompt", "")
		done <- result{conv, err}
	}()

	deadline := time.Now().Add(5 * time.Second)
	var seen string
	for time.Now().Before(deadline) {
		data, _ := os.ReadFile(ledger.AgentLogPath(job.ID))
		seen = string(data)
		if strings.Contains(seen, "first line") && strings.Contains(seen, "warning on stderr") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(seen, "first line") || !strings.Contains(seen, "warning on stderr") {
		t.Fatalf("agent.log did not fill while agy was running:\n%q", seen)
	}
	select {
	case <-done:
		t.Fatal("agy had already finished: the log was not read while it ran")
	default:
	}

	r := <-done
	if r.err != nil || r.conv != "conv-live-1" {
		t.Fatalf("conversation = %q, err = %v", r.conv, r.err)
	}
	final, _ := os.ReadFile(ledger.AgentLogPath(job.ID))
	if !strings.Contains(string(final), "conv-live-1") {
		t.Errorf("the result envelope must reach agent.log too:\n%s", final)
	}
	args, _ := os.ReadFile(argsFile)
	if want := "--log-file " + ledger.AgyLogPath(job.ID); !strings.Contains(string(args), want) {
		t.Errorf("agy was started with %q, want it to contain %q", strings.TrimSpace(string(args)), want)
	}
}

// When agent.log cannot be opened the run still works; the result just is not mirrored.
func TestRunAgyWorksWhenAgentLogCannotBeOpened(t *testing.T) {
	ledger := NewLedger(t.TempDir())
	d := NewDispatcher(ledger)
	d.AgyPath = installExecutableScript(t, t.TempDir(), "agy", `echo '{"conversation_id":"conv-nolog","status":"SUCCESS"}'`+"\n")
	job := &Job{ID: "DEN-LIVE-2", Ticket: "DEN-LIVE", Agent: "agy", Model: "m", Worktree: t.TempDir()}
	_ = os.MkdirAll(ledger.AgentLogPath(job.ID), 0o755) // a directory where the file should be

	_, logTail, _, conv, err := d.runAgy(context.Background(), job, "prompt", "")
	if err != nil || conv != "conv-nolog" || !strings.Contains(logTail, "conv-nolog") {
		t.Errorf("conv = %q, logTail = %q, err = %v", conv, logTail, err)
	}
}

// lateOutputJob makes a dispatcher and a job whose agy and aider are the same script.
func lateOutputJob(t *testing.T, id, script string) (*Dispatcher, *Job) {
	t.Helper()
	ledger := NewLedger(t.TempDir())
	d := NewDispatcher(ledger)
	d.AgyPath = installExecutableScript(t, t.TempDir(), "agent", script)
	d.AiderPath, d.LiteLLMURL, d.LiteLLMKey = d.AgyPath, "http://127.0.0.1:1/v1", "k"
	job := &Job{ID: id, Ticket: "DEN-LATE", Agent: "agy", Model: "m", Worktree: t.TempDir()}
	if err := os.MkdirAll(ledger.JobDir(job.ID), 0o755); err != nil {
		t.Fatal(err)
	}
	return d, job
}

// The agent ends with status 0 while a child still holds its output and writes the answer 600 ms
// later: far beyond the 100 ms the dispatcher used to give the copy. The run is a success and the
// answer is complete, whatever the load of the machine.
func TestAgentOutputWrittenAfterTheProcessEndedIsKept(t *testing.T) {
	const script = `echo "early line"
( sleep 0.6; echo '{"conversation_id":"conv-late-1","status":"SUCCESS"}' ) &
exit 0
`
	t.Run("agy", func(t *testing.T) {
		d, job := lateOutputJob(t, "DEN-LATE-1", script)
		code, logTail, _, conv, err := d.runAgy(context.Background(), job, "prompt", "")
		if err != nil || code != 0 || conv != "conv-late-1" {
			t.Fatalf("code = %d, conversation = %q, err = %v\n%s", code, conv, err, logTail)
		}
		final, _ := os.ReadFile(d.Ledger.AgentLogPath(job.ID))
		if !strings.Contains(string(final), "conv-late-1") || strings.Contains(logTail, outputIncomplete) {
			t.Errorf("agent.log = %q, logTail = %q", final, logTail)
		}
	})
	t.Run("aider", func(t *testing.T) {
		d, job := lateOutputJob(t, "DEN-LATE-2", script)
		code, logTail, err := d.runAider(context.Background(), job, "prompt")
		if err != nil || code != 0 || !strings.Contains(logTail, "early line") || !strings.Contains(logTail, "conv-late-1") {
			t.Fatalf("code = %d, err = %v, output = %q", code, err, logTail)
		}
	})
}

// processGone waits until no process with this id is left.
func processGone(t *testing.T, pidFile string) bool {
	t.Helper()
	data, err := os.ReadFile(pidFile)
	pid, convErr := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || convErr != nil {
		t.Fatalf("no child id in %s: %v %v", pidFile, err, convErr)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return true
		}
	}
	return false
}

// A child that never closes the output does not hold the dispatcher: after OutputDrain the run
// ends as exec.ErrWaitDelay, what was written is kept and marked as incomplete, and the child is
// stopped. A non-zero exit stays that exit, and a cancelled run ends at once.
func TestAgentChildThatKeepsTheOutputOpenIsBounded(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	holder := func(exit string) string {
		return "echo 'kept line'\nsleep 60 &\necho $! > " + pidFile + "\nexit " + exit + "\n"
	}
	run := func(t *testing.T, id, script string, ctx context.Context, agy bool) (int, string, error) {
		t.Helper()
		d, job := lateOutputJob(t, id, script)
		d.OutputDrain = 300 * time.Millisecond
		start := time.Now()
		var code int
		var logTail string
		var err error
		if agy {
			code, logTail, _, _, err = d.runAgy(ctx, job, "prompt", "")
		} else {
			code, logTail, err = d.runAider(ctx, job, "prompt")
		}
		if took := time.Since(start); took > 30*time.Second {
			t.Errorf("the run took %s: the wait is not bounded", took)
		}
		if !processGone(t, pidFile) {
			t.Error("the child that held the output is still running")
		}
		return code, logTail, err
	}
	for _, agy := range []bool{true, false} {
		t.Run(fmt.Sprintf("status 0 agy=%v", agy), func(t *testing.T) {
			code, logTail, err := run(t, "DEN-HOLD-1", holder("0"), context.Background(), agy)
			if !errors.Is(err, exec.ErrWaitDelay) || code == 0 {
				t.Errorf("code = %d, err = %v, want a failed run with exec.ErrWaitDelay", code, err)
			}
			if !strings.Contains(logTail, "kept line") || !strings.Contains(logTail, outputIncomplete) {
				t.Errorf("the output must be kept and marked as incomplete:\n%q", logTail)
			}
		})
		t.Run(fmt.Sprintf("status 3 agy=%v", agy), func(t *testing.T) {
			code, logTail, err := run(t, "DEN-HOLD-2", holder("3"), context.Background(), agy)
			var exitErr *exec.ExitError
			if code != 3 || !errors.As(err, &exitErr) || !strings.Contains(logTail, "kept line") {
				t.Errorf("code = %d, err = %v, output = %q, want exit status 3", code, err, logTail)
			}
		})
		t.Run(fmt.Sprintf("cancelled agy=%v", agy), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
			defer cancel()
			code, _, err := run(t, "DEN-HOLD-3", "echo $$ > "+pidFile+"\nsleep 60\n", ctx, agy)
			if err == nil || code == 0 || ctx.Err() == nil {
				t.Errorf("code = %d, err = %v, want a failed run after the deadline", code, err)
			}
		})
	}
}

// slowWriter takes its time for every write, as a starved copy does on a loaded machine.
type slowWriter struct {
	bytes.Buffer
	delay time.Duration
}

func (w *slowWriter) Write(p []byte) (int, error) {
	time.Sleep(w.delay)
	return w.Buffer.Write(p)
}

// When only the dispatcher's own copy is late (no process holds the output any more), the output
// is complete and the run keeps its exit status, however long the copy takes. A command that
// cannot start reports that, and a writer that fails makes the output incomplete.
func TestRunGroupJudgesTheOutputNotTheSpeedOfTheCopy(t *testing.T) {
	d := NewDispatcher(NewLedger(t.TempDir()))
	d.OutputDrain = 50 * time.Millisecond
	script := installExecutableScript(t, t.TempDir(), "agent", "echo one\necho two >&2\nexit 0\n")

	out, errOut := &slowWriter{delay: 400 * time.Millisecond}, &slowWriter{delay: 400 * time.Millisecond}
	if err := d.runGroup(exec.CommandContext(context.Background(), script), out, errOut); err != nil || out.String() != "one\n" || errOut.String() != "two\n" {
		t.Errorf("err = %v, stdout = %q, stderr = %q", err, out.String(), errOut.String())
	}

	var both bytes.Buffer
	if err := d.runGroup(exec.CommandContext(context.Background(), filepath.Join(t.TempDir(), "missing")), &both, &both); err == nil {
		t.Error("a command that cannot start must be an error")
	}

	closed, err := os.Create(filepath.Join(t.TempDir(), "closed"))
	if err != nil || closed.Close() != nil {
		t.Fatal(err)
	}
	if err := d.runGroup(exec.CommandContext(context.Background(), script), closed, &both); !errors.Is(err, exec.ErrWaitDelay) {
		t.Errorf("err = %v, want exec.ErrWaitDelay when the output could not be written", err)
	}
	if (&Dispatcher{}).outputDrain() != DefaultOutputDrain {
		t.Error("a dispatcher without OutputDrain uses the default")
	}
}
