package env

import (
	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/pkg/node/migrate"
	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ui/penpot/penpottest"
	"Dendrite/pkg/ui/penpot/rpc"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func useCompose(t *testing.T, err error) *[]string {
	t.Helper()
	var calls []string
	prev := cli.RunCompose
	cli.RunCompose = func(_ context.Context, _ io.Writer, file string, args ...string) error {
		calls = append(calls, file+" "+strings.Join(args, " "))
		return err
	}
	t.Cleanup(func() { cli.RunCompose = prev })
	return &calls
}

func TestMotor(t *testing.T) {
	calls := useCompose(t, nil)
	if out, code := cliOutput(t, "motor", "list"); code != cli.ExitOK || !strings.Contains(out, "Registered Service Catalog") {
		t.Fatalf("list: exit %d\n%s", code, out)
	}
	if out, code := cliOutput(t, "service", "ls", "--json"); code != cli.ExitOK || !strings.Contains(out, "{") {
		t.Fatalf("list --json: exit %d\n%s", code, out)
	}
	if out, code := cliOutput(t, "motor", "health", "litellm", "--deep"); code != cli.ExitOK || !strings.Contains(out, "Inspecting Health for Service 'litellm'") {
		t.Fatalf("health: exit %d\n%s", code, out)
	}
	if out, code := cliOutput(t, "motor", "health", "plane", "--json"); code != cli.ExitOK || !strings.Contains(out, `"healthy"`) {
		t.Fatalf("health --json: exit %d\n%s", code, out)
	}
	if _, code := cliOutput(t, "motor", "stop", "plane"); code != cli.ExitOK || len(*calls) != 1 || !strings.HasSuffix((*calls)[0], " down") {
		t.Fatalf("stop: exit %d, calls %v", code, *calls)
	}
	if _, code := cliOutput(t, "motor", "restart", "plane"); code != cli.ExitOK {
		t.Fatalf("restart: exit %d", code)
	}
	for _, args := range [][]string{{"motor", "start", "nope"}, {"motor", "health", "a", "b"}, {"motor", "ui-sync"}} {
		if _, code := cliOutput(t, args...); code != cli.ExitUsage {
			t.Errorf("%v: exit %d, want %d", args, code, cli.ExitUsage)
		}
	}
}

func TestMotor_StartAndComposeFailures(t *testing.T) {
	calls := useCompose(t, nil)
	t.Chdir(t.TempDir())
	if out, code := cliOutput(t, "motor", "start", "plane", "--target", "local"); code != cli.ExitOK || !strings.Contains(out, "not found; skipping container spinup") {
		t.Fatalf("start without a compose file: exit %d\n%s", code, out)
	}

	file := migrate.DefaultServiceCatalog()["plane"].ComposeFile
	if file == "" {
		t.Fatal("the plane profile must name a compose file")
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, code := cliOutput(t, "motor", "start", "plane", "--verify-mcp"); code != cli.ExitOK || len(*calls) == 0 {
		t.Fatalf("start with a compose file: exit %d, calls %v", code, *calls)
	}
	useCompose(t, errors.New("docker not running"))
	if out, code := cliOutput(t, "motor", "start", "plane"); code != cli.ExitError || !strings.Contains(out, "docker not running") {
		t.Fatalf("compose failure: exit %d\n%s", code, out)
	}
	if _, code := cliOutput(t, "motor", "stop", "plane"); code != cli.ExitError {
		t.Fatalf("stop failure: exit %d", code)
	}
}

func TestMotor_VerifyMCPFailsWhenPenpotOrTheTokenIsBroken(t *testing.T) {
	useCompose(t, nil)
	t.Chdir(t.TempDir())
	prev := penpotWait
	penpotWait = 100 * time.Millisecond
	t.Cleanup(func() { penpotWait = prev })
	recorded := penpottest.Serve()
	defer recorded.Close()
	for name, tc := range map[string]struct {
		url, token string
		code       int
		want       string
	}{
		"works":       {recorded.URL, penpottest.Token, cli.ExitOK, "read 2 designs"},
		"wrong token": {recorded.URL, "wrong-token", cli.ExitError, "refused the access token"},
		"no token":    {recorded.URL, "", cli.ExitError, "penpot is not configured"},
		"down":        {"http://127.0.0.1:1", penpottest.Token, cli.ExitError, "penpot is unreachable"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(rpc.BaseURLEnv, tc.url)
			t.Setenv(rpc.TokenEnv, tc.token)
			out, code := cliOutput(t, "motor", "start", "penpot", "--verify-mcp")
			testkit.Equal(t, "exit code", code, tc.code)
			testkit.Contains(t, out, tc.want)
			testkit.NotContains(t, out, "wrong-token")
		})
	}
}
