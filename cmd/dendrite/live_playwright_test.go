//go:build playwrightlive

package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"Dendrite/pkg/mcpserver/upstreams"
	"Dendrite/pkg/mcpserver/upstreams/upstreamtest"
	"Dendrite/pkg/npmlauncher"
	"Dendrite/pkg/testkit"
)

// firstCallLimit is far below the minute that Playwright waits for an answer to its own question (roots/list).
const firstCallLimit = 15 * time.Second

// TestLivePlaywright opens a local page in the browser of the pinned @playwright/mcp, through the built binary and with
// each launcher, within firstCallLimit, and checks that the server and its browser are gone after dendrite is
// terminated. It needs Bun, npx and Chrome, and the network when a launcher has not downloaded the package yet:
//
//	go test -count=1 -tags playwrightlive -run TestLivePlaywright ./cmd/dendrite
func TestLivePlaywright(t *testing.T) {
	dendrite := buildDendrite(t)
	for _, launcher := range []string{"bun", "npx"} {
		t.Run(launcher, func(t *testing.T) {
			t.Setenv(npmlauncher.Env, launcher)
			openPage(t, dendrite, launcher)
		})
	}
}

// openPage opens the page through the launcher that is set, and checks that it is the one that ran.
func openPage(t *testing.T, dendrite, launcher string) {
	t.Helper()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "<html><head><title>dendrite live page</title></head><body>ok</body></html>")
	}))
	defer page.Close()
	t.Setenv("DENDRITE_STATE_DIR", t.TempDir())
	h := startHost(t, dendrite, "--upstream", "playwright")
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
	testkit.Equal(t, "the server and a browser run", len(children) >= 3, true)
	npm := func(command string) bool { return strings.Contains(command, "npm exec @playwright/mcp@") }
	// bunx becomes the server's own process, while npm stays its parent
	testkit.Equal(t, "npm runs", slices.ContainsFunc(slices.Collect(maps.Values(children)), npm), launcher == "npx")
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
