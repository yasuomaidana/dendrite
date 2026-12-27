// Package procgroup runs a command as the leader of its own process group and reads its output to
// the end, so the result does not depend on how fast the output is copied.
package procgroup

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// DefaultDrain is how long children of a command that has ended may keep its output open.
const DefaultDrain = 2 * time.Second

// takeAfterDrain is how much output each copy still takes after the command ended.
const takeAfterDrain = 16 << 20

// Incomplete marks, in the output itself, a run whose output was cut.
const Incomplete = "output_incomplete"

// errStillOpen says that a process still held the output after the drain, errEndless that more
// output followed the end of the command than a copy takes.
var (
	errStillOpen = errors.New("the output was still open")
	errEndless   = errors.New("a process went on writing after the command ended, more than is taken")
)

// Run starts cmd (made with exec.CommandContext) in its own process group and copies its output
// until the output ends. Cancelling the context kills the whole group. When a process still holds
// the output drain after cmd ended, or when the output cannot be copied, what was written is kept
// and marked with Incomplete, the group is killed, and a run that ended with status 0 is reported
// as exec.ErrWaitDelay: its output may be incomplete, so it is not a success. A drain of 0 or less
// means DefaultDrain.
func Run(cmd *exec.Cmd, stdout, stderr io.Writer, drain time.Duration) error {
	return run(cmd, stdout, stderr, drain, takeAfterDrain, os.Pipe)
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

func run(cmd *exec.Cmd, stdout, stderr io.Writer, drain time.Duration, take int, pipe func() (*os.File, *os.File, error)) error {
	if drain <= 0 {
		drain = DefaultDrain
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	sinks := []io.Writer{stdout}
	if stderr != stdout {
		sinks = append(sinks, stderr)
	}
	ends, err := openPipes(len(sinks), pipe) // a read end and a write end for each sink
	defer func() {
		for _, f := range ends {
			_ = f.Close()
		}
	}()
	if err != nil {
		return err
	}
	cmd.Stdout, cmd.Stderr = ends[1], ends[len(ends)-1]
	if err := cmd.Start(); err != nil {
		return err
	}
	var ended atomic.Bool
	cut := make(chan error, len(sinks))
	for i, sink := range sinks {
		out := &afterExit{sink: sink, ended: &ended, left: take}
		go func() { cut <- copyOutput(out, ends[2*i]) }()
	}
	// The command is reaped (cmd.Wait) only after its group was killed: until then its id, which is
	// also the id of the group, cannot be given to another process.
	waitExited(cmd.Process.Pid)
	ended.Store(true)
	_, _ = ends[1].Close(), ends[len(ends)-1].Close()
	var incomplete error
	if cause := outputEnded(ends, cut, len(sinks), drain); cause != nil {
		_ = cmd.Cancel()
		incomplete = markIncomplete(stderr, cause, drain)
	}
	if err := cmd.Wait(); err != nil {
		return err
	}
	return incomplete
}

// openPipes opens n pipes and returns their ends, also the ones opened before a failure.
func openPipes(n int, pipe func() (*os.File, *os.File, error)) ([]*os.File, error) {
	var ends []*os.File
	for range n {
		r, w, err := pipe()
		if err != nil {
			return ends, err
		}
		ends = append(ends, r, w)
	}
	return ends, nil
}

// markIncomplete writes the reason for the cut output after it and returns it as exec.ErrWaitDelay.
func markIncomplete(stderr io.Writer, cause error, drain time.Duration) error {
	reason := "the output could not be copied: " + cause.Error()
	switch cause {
	case errStillOpen:
		reason = fmt.Sprintf("the output was still open %s after the command ended", drain)
	case errEndless:
		reason = cause.Error()
	}
	_, _ = fmt.Fprintf(stderr, "\n%s: %s; what follows is lost\n", Incomplete, reason)
	return fmt.Errorf("%w: %s", exec.ErrWaitDelay, reason)
}

// afterExit passes output on to sink and, once the command has ended, lets through at most left
// more bytes: a child that writes without end fills neither the memory nor the log.
type afterExit struct {
	sink  io.Writer
	ended *atomic.Bool
	left  int
}

func (w *afterExit) Write(p []byte) (int, error) {
	if w.ended.Load() {
		if w.left -= len(p); w.left < 0 {
			return 0, errEndless
		}
	}
	return w.sink.Write(p)
}

// waitExited waits until the process has ended and leaves it unreaped.
func waitExited(pid int) {
	var info [128]byte // room for a siginfo_t
	for {
		_, _, errno := syscall.Syscall6(syscall.SYS_WAITID, pidOnly, uintptr(pid), uintptr(unsafe.Pointer(&info)), syscall.WEXITED|syscall.WNOWAIT, 0, 0)
		if errno != syscall.EINTR {
			return
		}
	}
}

// pidOnly is P_PID, the id type of waitid(2) for one process; it is 1 on Linux and on macOS.
const pidOnly = 1

// outputEnded waits for every copy and reports why the output is incomplete, nil when each copy
// reached the end of its output. After drain the copies stop waiting for more output (see
// copyOutput).
func outputEnded(ends []*os.File, cut <-chan error, copies int, drain time.Duration) error {
	timer := time.AfterFunc(drain, func() {
		for i := 0; i < len(ends); i += 2 {
			_ = ends[i].SetReadDeadline(time.Now())
		}
	})
	defer timer.Stop()
	var cause error
	for range copies {
		if err := <-cut; err != nil && (cause == nil || cause == errStillOpen) {
			cause = err
		}
	}
	return cause
}

// copyOutput copies r to sink until the output ends and reports why it was cut, nil when it was
// not. When the read deadline passes it stops waiting for more, but it still takes what is already
// written, with reads that never wait: a late copy or a slow sink loses nothing. The output is cut
// only when a process still holds it open (errStillOpen), when the sink has had its share after the
// end of the command (errEndless, a child that writes without end), or when it cannot be copied. A
// copy that stops early closes r, so that a process which still writes gets a broken pipe and is
// not left blocked on a full one.
func copyOutput(sink io.Writer, r *os.File) error {
	_, err := io.Copy(sink, r)
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		if err != nil {
			_ = r.Close()
		}
		return err
	}
	// A read after its deadline fails before it looks at the pipe, so the deadline goes first.
	_ = r.SetReadDeadline(time.Time{})
	buf := make([]byte, 32<<10)
	for {
		n, err := readNow(r, buf)
		if n <= 0 && err != nil {
			return errStillOpen // nothing there while a process holds it
		}
		if n <= 0 {
			return nil // the end of the output
		}
		if _, err := sink.Write(buf[:n]); err != nil {
			return err
		}
	}
}

// readNow reads what is in the pipe at this moment and never waits: 0 bytes and no error is the
// end of the output, an error means there is nothing to read yet.
func readNow(r *os.File, buf []byte) (n int, err error) {
	conn, _ := r.SyscallConn() // it fails only for a nil file
	connErr := conn.Read(func(fd uintptr) bool {
		for n, err = syscall.Read(int(fd), buf); err == syscall.EINTR; n, err = syscall.Read(int(fd), buf) {
		}
		return true
	})
	return n, errors.Join(err, connErr)
}
