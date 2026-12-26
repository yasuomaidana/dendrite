//go:build playwrightlive

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"Dendrite/pkg/mcpserver/upstreams"
	"Dendrite/pkg/mcpserver/upstreams/upstreamtest"
	"Dendrite/pkg/testkit"
)

// firstCallLimit is far below the minute that Playwright waits for an answer to its own question (roots/list).
const firstCallLimit = 15 * time.Second

// TestLivePlaywright opens a local page in the browser of the pinned @playwright/mcp, through the built binary,
// within firstCallLimit, and checks that the server and its browser are gone after dendrite is terminated. It needs npx and Chrome, and the
// network when npx has not downloaded the package yet:
//
//	go test -count=1 -tags playwrightlive -run TestLivePlaywright ./cmd/dendrite
func TestLivePlaywright(t *testing.T) {
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "<html><head><title>dendrite live page</title></head><body>ok</body></html>")
	}))
	defer page.Close()
	t.Setenv("DENDRITE_STATE_DIR", t.TempDir())
	h := startHost(t, buildDendrite(t), "--upstream", "playwright")
	connected := func() bool {
		status, _ := h.call(t, upstreams.StatusTool, nil)
		return strings.Contains(status, `"playwright": "ok: `)
	}
	testkit.Equal(t, "playwright is connected", upstreamtest.Eventually(time.Minute, connected), true)
	begin := time.Now()
	got, failed := h.call(t, "playwright_browser_navigate", map[string]any{"url": page.URL})
	took := time.Since(begin)
	t.Logf("the first playwright_* call took %s", took)
	testkit.Equal(t, "the first call is fast enough", took < firstCallLimit, true)
	testkit.Equal(t, "browser_navigate is an error", failed, false)
	testkit.Contains(t, got, "dendrite live page")

	children := descendants(t, h.cmd.Process.Pid)
	testkit.Equal(t, "npx, the server and a browser run", len(children) >= 3, true)
	testkit.Check(t, h.cmd.Process.Signal(syscall.SIGTERM))
	for pid, command := range children {
		if !upstreamtest.Eventually(upstreamtest.Limit/2, func() bool { return syscall.Kill(pid, 0) != nil }) {
			t.Errorf("process %d still runs: %s", pid, command)
		}
	}
}

// descendants are the commands of all processes below pid.
func descendants(t *testing.T, pid int) map[int]string {
	t.Helper()
	out := testkit.Build(t, func() ([]byte, error) { return exec.Command("ps", "-Ao", "pid=,ppid=,comm=").Output() })
	family, found := map[int]bool{pid: true}, map[int]string{}
	for grown := true; grown; {
		grown = false
		for _, line := range strings.Split(string(out), "\n") {
			var child, parent int
			if _, err := fmt.Sscan(line, &child, &parent); err != nil || !family[parent] || family[child] {
				continue
			}
			family[child], found[child], grown = true, line, true
		}
	}
	return found
}
