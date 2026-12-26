// Package procgroup runs a command as the leader of its own process group and reads its output to
// the end, so the result does not depend on how fast the output is copied.
package procgroup

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// DefaultDrain is how long children of a command that has ended may keep its output open.
const DefaultDrain = 2 * time.Second

// Incomplete marks, in the output itself, a run whose output was cut.
const Incomplete = "output_incomplete"

// Run starts cmd (made with exec.CommandContext) in its own process group and copies its output
// until the output ends. Cancelling the context kills the whole group. When a process still holds
// the output drain after cmd ended, what was written is kept and marked with Incomplete, the group
// is killed, and a run that ended with status 0 is reported as exec.ErrWaitDelay: its output may
// be incomplete, so it is not a success. A drain of 0 or less means DefaultDrain.
func Run(cmd *exec.Cmd, stdout, stderr io.Writer, drain time.Duration) error {
	return run(cmd, stdout, stderr, drain, os.Pipe)
}

// ExitCode is the exit status err stands for: 0 for nil, 1 when the command gave none.
func ExitCode(err error) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	if err != nil {
		return 1
	}
	return 0
}

func run(cmd *exec.Cmd, stdout, stderr io.Writer, drain time.Duration, pipe func() (*os.File, *os.File, error)) error {
	if drain <= 0 {
		drain = DefaultDrain
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	sinks := []io.Writer{stdout}
	if stderr != stdout {
		sinks = append(sinks, stderr)
	}
	var ends []*os.File // a read end and a write end for each sink
	defer func() {
		for _, f := range ends {
			_ = f.Close()
		}
	}()
	for range sinks {
		r, w, err := pipe()
		if err != nil {
			return err
		}
		ends = append(ends, r, w)
	}
	cmd.Stdout, cmd.Stderr = ends[1], ends[len(ends)-1]
	if err := cmd.Start(); err != nil {
		return err
	}
	cut := make(chan bool, len(sinks))
	for i, sink := range sinks {
		go func() {
			_, err := io.Copy(sink, ends[2*i])
			cut <- err != nil
		}()
	}
	err := cmd.Wait()
	_, _ = ends[1].Close(), ends[len(ends)-1].Close()
	if !outputEnded(ends, cut, len(sinks), drain) {
		_ = cmd.Cancel()
		_, _ = fmt.Fprintf(stderr, "\n%s: the output was still open %s after the command ended; what follows is lost\n", Incomplete, drain)
		if err == nil {
			err = exec.ErrWaitDelay
		}
	}
	return err
}

// outputEnded waits for every copy and reports whether each one reached the end of its output.
// After drain the copies stop waiting for more: they still take what was already written, so a
// late copy loses nothing, and only output that a process still holds open counts as cut.
func outputEnded(ends []*os.File, cut <-chan bool, copies int, drain time.Duration) bool {
	timer := time.AfterFunc(drain, func() {
		for i := 0; i < len(ends); i += 2 {
			_ = ends[i].SetReadDeadline(time.Now())
		}
	})
	defer timer.Stop()
	ended := true
	for range copies {
		if <-cut {
			ended = false
		}
	}
	return ended
}
