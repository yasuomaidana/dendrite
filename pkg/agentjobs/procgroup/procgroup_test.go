package procgroup

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// script writes an executable shell script and returns a command for it.
func script(t *testing.T, ctx context.Context, body string) *exec.Cmd {
	t.Helper()
	path := filepath.Join(t.TempDir(), "command")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return exec.CommandContext(ctx, path)
}

// slowWriter takes its time for every write, as a starved copy does on a loaded machine. The buffer
// is a named field, so that io.Copy has to use Write.
type slowWriter struct {
	buf   bytes.Buffer
	delay time.Duration
}

func (w *slowWriter) Write(p []byte) (int, error) {
	time.Sleep(w.delay)
	return w.buf.Write(p)
}

// When only our own copy is late (no process holds the output any more), the output is complete
// and the run keeps its exit status, however long the copy takes and however much is waiting.
func TestRunJudgesTheOutputNotTheSpeedOfTheCopy(t *testing.T) {
	out, errOut := &slowWriter{delay: 400 * time.Millisecond}, &slowWriter{delay: 400 * time.Millisecond}
	err := Run(script(t, context.Background(), "echo one\necho two >&2\nexit 0\n"), out, errOut, 50*time.Millisecond)
	if err != nil || out.buf.String() != "one\n" || errOut.buf.String() != "two\n" {
		t.Errorf("err = %v, stdout = %q, stderr = %q", err, out.buf.String(), errOut.buf.String())
	}

	// 60000 bytes fit in the pipe: all of it is written and the command has ended before the slow
	// copy has taken its first part.
	big := &slowWriter{delay: 300 * time.Millisecond}
	err = Run(script(t, context.Background(), "head -c 60000 /dev/zero | tr '\\0' 'x'\nexit 0\n"), big, big, 50*time.Millisecond)
	if err != nil || big.buf.Len() != 60000 {
		t.Errorf("err = %v, %d of 60000 bytes copied: %.80q", err, big.buf.Len(), big.buf.String())
	}
}

// A child that writes without end is stopped too: the copy takes a limited amount after the
// drain, the run is marked as cut and the child is killed.
func TestRunStopsAChildThatWritesForEver(t *testing.T) {
	sink := &slowWriter{delay: 200 * time.Millisecond}
	cmd := script(t, context.Background(), "yes line &\nexit 0\n")
	start := time.Now()
	err := run(cmd, sink, sink, 100*time.Millisecond, 1, os.Pipe)
	if !errors.Is(err, exec.ErrWaitDelay) || !strings.Contains(sink.buf.String(), Incomplete) || time.Since(start) > 30*time.Second {
		t.Errorf("err = %v after %s, marked = %v", err, time.Since(start), strings.Contains(sink.buf.String(), Incomplete))
	}
	for deadline := time.Now().Add(20 * time.Second); syscall.Kill(-cmd.Process.Pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the child that writes for ever is still running")
		}
	}
}

// brokenAfter accepts its first write slowly and refuses every later one.
type brokenAfter struct{ writes int }

func (w *brokenAfter) Write(p []byte) (int, error) {
	if w.writes++; w.writes > 1 {
		return 0, os.ErrClosed
	}
	time.Sleep(300 * time.Millisecond)
	return len(p), nil
}

// Output that cannot be written after the drain is cut output, not a success.
func TestRunReportsOutputItCouldNotWriteAfterTheDrain(t *testing.T) {
	var errOut bytes.Buffer
	cmd := script(t, context.Background(), "head -c 60000 /dev/zero\nexit 0\n")
	if err := Run(cmd, &brokenAfter{}, &errOut, 50*time.Millisecond); !errors.Is(err, exec.ErrWaitDelay) {
		t.Errorf("err = %v, want exec.ErrWaitDelay", err)
	}
}

// Output that a child writes after the command ended with status 0 belongs to the run.
func TestRunKeepsOutputWrittenAfterTheCommandEnded(t *testing.T) {
	var both bytes.Buffer
	err := Run(script(t, context.Background(), "echo early\n( sleep 0.6; echo late ) &\nexit 0\n"), &both, &both, 0)
	if err != nil || both.String() != "early\nlate\n" {
		t.Errorf("err = %v, output = %q", err, both.String())
	}
}

// A child that never closes the output: the wait is bounded, the output is kept and marked, a
// status 0 is exec.ErrWaitDelay and another status stays what it was.
func TestRunStopsAChildThatKeepsTheOutputOpen(t *testing.T) {
	for _, status := range []string{"0", "3"} {
		var out, errOut bytes.Buffer
		start := time.Now()
		err := Run(script(t, context.Background(), "echo kept\nsleep 60 &\nexit "+status+"\n"), &out, &errOut, 200*time.Millisecond)
		if took := time.Since(start); took > 30*time.Second {
			t.Errorf("status %s: the run took %s", status, took)
		}
		if out.String() != "kept\n" || !strings.Contains(errOut.String(), Incomplete) {
			t.Errorf("status %s: stdout = %q, stderr = %q", status, out.String(), errOut.String())
		}
		if want := map[string]int{"0": 1, "3": 3}[status]; ExitCode(err) != want || errors.Is(err, exec.ErrWaitDelay) != (status == "0") {
			t.Errorf("status %s: err = %v", status, err)
		}
	}
}

func TestRunReportsCancelStartAndWriteFailures(t *testing.T) {
	var both bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := Run(script(t, ctx, "sleep 60 &\nsleep 60\n"), &both, &both, 0); err == nil || time.Since(start) > 30*time.Second {
		t.Errorf("a cancelled run must end at once as an error: %v after %s", err, time.Since(start))
	}
	if strings.Contains(both.String(), Incomplete) {
		t.Errorf("a cancelled run whose whole group was killed must end with its output, not wait for the drain: %q", both.String())
	}

	missing := exec.CommandContext(context.Background(), filepath.Join(t.TempDir(), "missing"))
	if err := Run(missing, &both, &both, 0); err == nil || ExitCode(err) != 1 {
		t.Errorf("a command that cannot start must be an error with code 1: %v", err)
	}

	closed, err := os.Create(filepath.Join(t.TempDir(), "closed"))
	if err != nil || closed.Close() != nil {
		t.Fatal(err)
	}
	if err := Run(script(t, context.Background(), "echo one\n"), closed, &both, 0); !errors.Is(err, exec.ErrWaitDelay) {
		t.Errorf("err = %v, want exec.ErrWaitDelay when the output could not be written", err)
	}
	if ExitCode(nil) != 0 {
		t.Error("no error is exit code 0")
	}
}

// A pipe that cannot be opened is reported, and the pipes opened before it are closed.
func TestRunReportsAPipeThatCannotBeOpened(t *testing.T) {
	for failAt := 1; failAt <= 2; failAt++ {
		calls := 0
		var opened []*os.File
		pipe := func() (*os.File, *os.File, error) {
			if calls++; calls == failAt {
				return nil, nil, os.ErrInvalid
			}
			r, w, err := os.Pipe()
			opened = append(opened, r, w)
			return r, w, err
		}
		var out, errOut bytes.Buffer
		if err := run(script(t, context.Background(), "exit 0\n"), &out, &errOut, 0, takeAfterDrain, pipe); !errors.Is(err, os.ErrInvalid) {
			t.Errorf("pipe %d: err = %v", failAt, err)
		}
		for _, f := range opened {
			if f.Close() == nil {
				t.Errorf("pipe %d: an opened pipe was left open", failAt)
			}
		}
	}
}
