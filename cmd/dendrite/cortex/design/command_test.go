package design

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/cmd/dendrite/internal/clitest"
	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ui/penpot/penpottest"
	"Dendrite/pkg/ui/penpot/setup"

	"github.com/spf13/cobra"
)

func TestMain(m *testing.M) { clitest.Main(m) }

const fileURL = "http://localhost:9000/#/workspace?file-id=" + penpottest.Scratch

// project is an empty repository beside a Penpot that answers; the commands run in it.
func project(t *testing.T) {
	t.Helper()
	clitest.PlainOutput(t)
	srv := penpottest.Serve()
	t.Cleanup(srv.Close)
	t.Setenv("PENPOT_BACKEND_URL", srv.URL)
	t.Setenv("PENPOT_ACCESS_TOKEN", penpottest.Token)
	t.Setenv("DENDRITE_HOME", t.TempDir())
	t.Setenv("DENDRITE_STATE_DIR", t.TempDir())
	root := t.TempDir()
	testkit.GitInit(t, root, "main")
	t.Chdir(root)
}

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out strings.Builder
	err := clitest.RunWith(context.Background(), &out, NewCmd(), append([]string{"design"}, args...)...)
	testkit.NotContains(t, out.String(), penpottest.Token)
	return out.String(), err
}

func TestConnectThenDoctorPassInAnEmptyProject(t *testing.T) {
	project(t)
	out, err := run(t, "doctor")
	testkit.Equal(t, "exit code before", cli.ExitCodeFor(err), cli.ExitError)
	testkit.Contains(t, out, "[✗] file: the project is not connected", "fix: dendrite cortex design connect")

	out, err = run(t, "connect", fileURL)
	testkit.Check(t, err)
	testkit.Contains(t, out, "[✓] Connected this project to dendrite-scratch, revision ", "dendrite directive set penpot.sync=true",
		"dendrite directive set design.drift_gate=true", "dendrite cortex design doctor")

	out, err = run(t, "doctor")
	testkit.Check(t, err)
	testkit.Contains(t, out, "[✓] service", "[✓] token", "[✓] file: dendrite-scratch", "[✓] mcp tools", "[!] hook", "Known limits:")
	testkit.NotContains(t, out, "[✗]")
}

func TestJSONAnswers(t *testing.T) {
	project(t)
	out, err := run(t, "connect", fileURL, "--json")
	testkit.Check(t, err)
	var file setup.File
	testkit.Check(t, json.Unmarshal([]byte(out), &file))
	testkit.Equal(t, "file", file.ID, penpottest.Scratch)

	out, err = run(t, "doctor", "--json")
	testkit.Check(t, err)
	var rep setup.Report
	testkit.Check(t, json.Unmarshal([]byte(out), &rep))
	testkit.Equal(t, "passes", rep.OK, true)
}

func TestWhatIsNoFileIsNotConnected(t *testing.T) {
	project(t)
	_, err := run(t, "connect", "http://localhost/x")
	testkit.Equal(t, "exit code", cli.ExitCodeFor(err), cli.ExitUsage)
	_, err = run(t, "connect", strings.ReplaceAll(fileURL, penpottest.Scratch, penpottest.Unknown))
	testkit.Equal(t, "exit code", cli.ExitCodeFor(err), cli.ExitError)
}

// The doctor looks at the commands of the binary it is part of, because `test plan` comes with a later release.
func TestTheDoctorFindsTheTestCommands(t *testing.T) {
	root := &cobra.Command{Use: "dendrite"}
	reflex := &cobra.Command{Use: "reflex", Aliases: []string{"test"}}
	root.AddCommand(reflex)
	testkit.Equal(t, "without them", hasTestCommands(root), false)
	reflex.AddCommand(&cobra.Command{Use: "plan <description>"})
	testkit.Equal(t, "with one", hasTestCommands(root), false)
	reflex.AddCommand(&cobra.Command{Use: "run"})
	testkit.Equal(t, "with both", hasTestCommands(root), true)
}

func TestOutsideARepositoryTheCurrentDirectoryIsTheProject(t *testing.T) {
	project(t)
	t.Chdir(t.TempDir())
	_, err := run(t, "connect", fileURL)
	testkit.Check(t, err)
	out, err := run(t, "doctor")
	testkit.Check(t, err)
	testkit.Contains(t, out, "not a git repository", "git init && dendrite soma prepare")
}

// Automation reads the answer and the exit code, also when Penpot is stopped, silent or behind a proxy without it.
func TestTheDoctorAnswersInTimeWhenPenpotDoesNot(t *testing.T) {
	release := make(chan struct{})
	silent := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer silent.Close()
	defer close(release)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer proxy.Close()
	stopped := httptest.NewServer(nil)
	stopped.Close()
	project(t)
	for name, url := range map[string]string{"stopped": stopped.URL, "silent": silent.URL, "502": proxy.URL} {
		t.Setenv("PENPOT_BACKEND_URL", url)
		start := time.Now()
		out, err := run(t, "doctor", "--json")
		if took := time.Since(start); took > checkTimeout+2*time.Second {
			t.Errorf("%s: the doctor took %v", name, took)
		}
		testkit.Equal(t, name+": exit code", cli.ExitCodeFor(err), cli.ExitError)
		var rep setup.Report
		testkit.Check(t, json.Unmarshal([]byte(out), &rep))
		testkit.Equal(t, name+": passes", rep.OK, false)
		testkit.Equal(t, name+": service", rep.Checks[0].Status, setup.Failed)
	}
}
