// Package upstreamtest puts a small local MCP server in the place of npx, so tests can start the Playwright upstream
// without Node.js, and can see whether its processes are gone afterwards.
package upstreamtest

import (
	_ "embed"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"Dendrite/pkg/testkit"
)

//go:embed npx.sh
var script string

// Limit is how long a process may take to start or to answer.
const Limit = 20 * time.Second

// stopLimit is more than the 2 s that a server gets to leave by itself before it is killed.
const stopLimit = 5 * time.Second

// Server is the stand-in for npx of one test.
type Server struct {
	t   testkit.EnvT
	dir string
}

// Install puts the stand-in first on PATH.
func Install(t testkit.EnvT) Server {
	t.Helper()
	dir := t.TempDir()
	testkit.WriteFile(t, filepath.Join(dir, "npx"), script, 0o755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return Server{t, dir}
}

// Pause makes a server that starts from now on wait before it answers, until the returned function is called.
func (s Server) Pause() (resume func()) {
	s.t.Helper()
	file := filepath.Join(s.dir, "wait")
	testkit.WriteFile(s.t, file, "", 0o644)
	return func() { _ = os.Remove(file) }
}

// Polite makes a server leave by itself when its stdin is closed.
func (s Server) Polite() {
	s.t.Helper()
	testkit.WriteFile(s.t, filepath.Join(s.dir, "polite"), "", 0o644)
}

// Started says whether a server was started.
func (s Server) Started() bool { return len(s.pids()) > 0 }

// Environment is the names of the variables that the server was started with, each on a line of its own.
func (s Server) Environment() string {
	s.t.Helper()
	return "\n" + string(testkit.Build(s.t, func() ([]byte, error) { return os.ReadFile(filepath.Join(s.dir, "env")) }))
}

// pids are the server and its child, once they run.
func (s Server) pids() []int {
	data, _ := os.ReadFile(filepath.Join(s.dir, "pids"))
	if !strings.HasSuffix(string(data), "\n") {
		return nil
	}
	var out []int
	for _, field := range strings.Fields(string(data)) {
		pid, _ := strconv.Atoi(field)
		out = append(out, pid)
	}
	return out
}

// WaitStarted waits until the server and its child run.
func (s Server) WaitStarted() {
	s.t.Helper()
	testkit.Equal(s.t, "the server was started", Eventually(Limit, s.Started), true)
}

// CheckGone reports a server or a child of it that still runs.
func (s Server) CheckGone() {
	s.t.Helper()
	pids := s.pids()
	if len(pids) != 2 {
		s.t.Fatalf("processes = %v, want the server and its child", pids)
	}
	gone := func(pid int) bool { return syscall.Kill(pid, 0) != nil }
	Eventually(stopLimit, func() bool { return gone(pids[0]) && gone(pids[1]) })
	for _, pid := range pids {
		if !gone(pid) {
			s.t.Errorf("process %d still runs", pid)
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
}

// Eventually says whether ok becomes true within limit.
func Eventually(limit time.Duration, ok func() bool) bool {
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return true
		}
	}
	return ok()
}
