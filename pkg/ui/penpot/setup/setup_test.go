package setup

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"Dendrite/pkg/env/bootstrap"
	"Dendrite/pkg/npmlauncher"
	"Dendrite/pkg/personalcontext/canvas"
	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ui/penpot/penpottest"
	"Dendrite/pkg/ui/penpot/rpc"
)

const fileURL = "http://localhost:9000/#/workspace?file-id=" + penpottest.Scratch

// setToken stores the token without leaving it in the history of the shell. A read without a terminal fails, so
// nothing is overwritten then.
const setToken = `read -rs T && dendrite soma secrets ensure --set PENPOT_ACCESS_TOKEN="$T"`

// scratch is an empty project beside a Penpot that answers, on a machine without any optional program.
func scratch(t *testing.T) Options {
	t.Helper()
	srv := penpottest.Serve()
	t.Cleanup(srv.Close)
	t.Setenv(rpc.BaseURLEnv, srv.URL)
	t.Setenv(rpc.TokenEnv, penpottest.Token)
	t.Setenv("DENDRITE_STATE_DIR", t.TempDir())
	t.Setenv("DENDRITE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("DENDRITE_DENDRITE_CORE_BIN", "/nonexistent/core")
	t.Setenv("DENDRITE_DENDRITE_RAG_BIN", "/nonexistent/rag")
	git := testkit.Build(t, func() (string, error) { return exec.LookPath("git") })
	bin := t.TempDir()
	testkit.Check(t, os.Symlink(git, filepath.Join(bin, "git")))
	t.Setenv("PATH", bin)
	t.Setenv(npmlauncher.Env, "")
	root := t.TempDir()
	testkit.GitInit(t, root, "main")
	return Options{Root: root, Canvas: closedAddress(t), Timeout: 5 * time.Second}
}

// closedAddress is the address of a server that has stopped.
func closedAddress(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(nil)
	srv.Close()
	return srv.URL + "/mcp"
}

func connected(t *testing.T) Options {
	t.Helper()
	o := scratch(t)
	testkit.Build(t, func() (*File, error) { return Connect(t.Context(), fileURL) })
	return o
}

// check runs the doctor and returns its report and the check of that name.
func check(t *testing.T, o Options, name string) (Report, Check) {
	t.Helper()
	rep := Doctor(t.Context(), o)
	for _, c := range rep.Checks {
		if c.Name == name {
			return rep, c
		}
	}
	t.Fatalf("no check %q in %+v", name, rep.Checks)
	return rep, Check{}
}

// wants compares the status of a check and looks for parts of its detail and fix.
func wants(t *testing.T, c Check, status Status, detail, fix string) {
	t.Helper()
	testkit.Equal(t, c.Name+": status ("+c.Detail+")", c.Status, status)
	testkit.Contains(t, c.Detail, detail)
	testkit.Contains(t, c.Fix, fix)
	testkit.NotContains(t, c.Detail+c.Fix, penpottest.Token)
}

func TestAnEmptyProjectPassesOnceItIsConnected(t *testing.T) {
	o := scratch(t)
	rep, c := check(t, o, "file")
	testkit.Equal(t, "passes unconnected", rep.OK, false)
	wants(t, c, Failed, "not connected", "dendrite cortex design connect '<file-url>'")

	got := testkit.Build(t, func() (*File, error) { return Connect(t.Context(), fileURL) })
	testkit.Equal(t, "file", got.Name, "dendrite-scratch")
	testkit.Equal(t, "has boards, tokens and components", got.Boards > 0 && got.Tokens > 0 && got.Components > 0, true)

	rep, c = check(t, o, "file")
	testkit.Equal(t, "passes", rep.OK, true)
	wants(t, c, OK, "dendrite-scratch", "")
	for _, c := range rep.Checks {
		if c.Status != OK && c.Fix == "" {
			t.Errorf("%s has no fix: %s", c.Name, c.Detail)
		}
	}
	testkit.Contains(t, strings.Join(rep.Limits, "\n"), "penpot_export_svg", "5 s")
	entries := testkit.Build(t, func() ([]os.DirEntry, error) { return os.ReadDir(o.Root) })
	testkit.Equal(t, "files in the project (.git only)", len(entries), 1)
}

func TestConnectStoresNothingItKnowsToBeWrong(t *testing.T) {
	scratch(t)
	for url, want := range map[string]string{
		"http://localhost/x": "not a Penpot workspace or view link",
		strings.ReplaceAll(fileURL, penpottest.Scratch, penpottest.Unknown): "PENPOT_BACKEND_URL",
	} {
		_, err := Connect(t.Context(), url)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", url, err, want)
		}
	}
	link := testkit.Build(t, canvas.ProjectFile)
	testkit.Equal(t, "nothing is stored", link == nil, true)
}

func TestConnectKeepsALinkItCannotCheck(t *testing.T) {
	scratch(t)
	t.Setenv(rpc.TokenEnv, "")
	_, err := Connect(t.Context(), fileURL)
	testkit.Contains(t, errText(err), "the link is stored, but", setToken)
	testkit.Equal(t, "stored", testkit.Build(t, canvas.ProjectFile).FileID, penpottest.Scratch)
}

func TestConnectReportsADamagedStore(t *testing.T) {
	o := scratch(t)
	testkit.WriteFile(t, filepath.Join(os.Getenv("DENDRITE_STATE_DIR"), "canvas_relations.json"), "{broken", 0o600)
	_, err := Connect(t.Context(), fileURL)
	testkit.Contains(t, errText(err), "canvas_relations.json")
	_, c := check(t, o, "file")
	wants(t, c, Failed, "canvas_relations.json", "dendrite cortex design connect")
}

func errText(err error) string {
	if err == nil {
		return "no error"
	}
	return err.Error()
}

// A broken service or token is named once; what could not be checked because of it is no failure of its own.
func TestEachBrokenPrerequisiteIsNamedOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		url, token string
		broken     string
		detail     string
		fix        string
		unchecked  []string
	}{
		"Penpot is down": {url: closedAddress(t), token: penpottest.Token, broken: "service", detail: "no answer",
			fix: "dendrite motor start penpot", unchecked: []string{"token", "file", "mcp tools"}},
		"no token": {broken: "token", detail: "PENPOT_ACCESS_TOKEN is empty",
			fix: setToken, unchecked: []string{"file", "mcp tools"}},
		"a refused token": {token: "wrong-token", broken: "token", detail: "refused",
			fix: setToken, unchecked: []string{"file", "mcp tools"}},
	} {
		t.Run(name, func(t *testing.T) {
			o := connected(t)
			if tc.url != "" {
				t.Setenv(rpc.BaseURLEnv, tc.url)
			}
			t.Setenv(rpc.TokenEnv, tc.token)
			rep, c := check(t, o, tc.broken)
			testkit.Equal(t, "passes", rep.OK, false)
			wants(t, c, Failed, tc.detail, tc.fix)
			for _, other := range tc.unchecked {
				_, c := check(t, o, other)
				wants(t, c, Warning, "not checked", tc.broken)
			}
		})
	}
}

// The file is gone, while the service and the token are fine.
func TestAFileThatIsGoneIsNamed(t *testing.T) {
	o := connected(t)
	link := testkit.Build(t, canvas.ProjectFile)
	link.FileID = penpottest.Unknown
	testkit.Check(t, canvas.ConnectProject(*link))
	rep, c := check(t, o, "file")
	testkit.Equal(t, "passes", rep.OK, false)
	wants(t, c, Failed, "no file", "dendrite cortex design connect")
}

// Penpot answers, but not to the calls behind the MCP tools, or not in a way that can be read.
func TestAnAnswerThatMakesNoSenseIsAFailure(t *testing.T) {
	o := connected(t)
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "get-teams") {
			_, _ = w.Write([]byte(`[{"id":"team"}]`))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer broken.Close()
	t.Setenv(rpc.BaseURLEnv, broken.URL)
	_, c := check(t, o, "file")
	wants(t, c, Failed, "HTTP 500", "dendrite motor health penpot")
	_, c = check(t, o, "mcp tools")
	wants(t, c, Failed, "500", "dendrite motor start penpot --verify-mcp")
}

func TestASilentPenpotCostsOneTimeLimitForAllChecks(t *testing.T) {
	o := connected(t)
	release := make(chan struct{})
	silent := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer silent.Close()
	defer close(release)
	t.Setenv(rpc.BaseURLEnv, silent.URL)
	o.Timeout = time.Second
	start := time.Now()
	_, c := check(t, o, "service")
	if took := time.Since(start); took > 3*time.Second { // one after the other they take 4 s
		t.Errorf("the doctor took %v", took)
	}
	wants(t, c, Failed, "no answer", "dendrite motor start penpot")
}

func TestTheHookIsNeededOnlyForTheBackSync(t *testing.T) {
	o := connected(t)
	_, c := check(t, o, "hook")
	wants(t, c, Warning, "not installed", "dendrite soma prepare")

	directives := filepath.Join(o.Root, ".github", "dendrite", "directives.toml")
	testkit.WriteFile(t, directives, "schema = 1\n[penpot]\nsync = true\n", 0o644)
	rep, c := check(t, o, "hook")
	wants(t, c, Failed, "penpot.sync is on", "dendrite soma prepare")
	testkit.Equal(t, "passes", rep.OK, false)

	hook := filepath.Join(o.Root, ".githooks", "post-merge")
	testkit.WriteFile(t, hook, "#!/bin/sh\ndendrite hook post-merge || true\n", 0o644)
	testkit.Git(t, o.Root, "config", "core.hooksPath", ".githooks")
	_, c = check(t, o, "hook")
	wants(t, c, Failed, "not installed", "dendrite soma prepare") // git ignores a hook that is not executable
	testkit.Check(t, os.Chmod(hook, 0o755))
	_, c = check(t, o, "hook")
	wants(t, c, OK, "writes", "")
	testkit.Check(t, os.Remove(directives))
	_, c = check(t, o, "hook")
	wants(t, c, OK, "dendrite directive set penpot.sync=true", "")

	testkit.WriteFile(t, directives, "nonsense", 0o644)
	_, c = check(t, o, "hook")
	wants(t, c, Failed, "directives.toml", "dendrite directive list")
}

func TestTheHookOutsideTheUsualPlace(t *testing.T) {
	o := connected(t)
	own := filepath.Join(t.TempDir(), "hooks")
	testkit.Git(t, o.Root, "config", "core.hooksPath", own)
	_, c := check(t, o, "hook")
	wants(t, c, Warning, "not installed", "add `dendrite hook post-merge || true` to "+filepath.Join(own, "post-merge"))
	o.Root = t.TempDir()
	_, c = check(t, o, "hook")
	wants(t, c, Warning, "not a git repository", "git init")
}

func TestOptionalPartsOnlyWarn(t *testing.T) {
	o := connected(t)
	rep := Doctor(t.Context(), o)
	testkit.Equal(t, "passes without them", rep.OK, true)
	optional := map[string]string{"agents": "dendrite soma prepare", "interactive penpot": "official_penpot", "test commands": "dendrite update",
		"browser tests": "install Bun (https://bun.com) or Node.js", "load tests": "k6", "dendrite-core": "dendrite update", "dendrite-rag": "dendrite update"}
	for name, fix := range optional {
		_, c := check(t, o, name)
		wants(t, c, Warning, "", fix)
	}

	listener := testkit.Build(t, func() (net.Listener, error) { return net.Listen("tcp", "127.0.0.1:0") })
	defer listener.Close()
	o.Canvas = "http://" + listener.Addr().String() + "/mcp"
	o.TestCommands = true
	for _, program := range []string{"npx", "k6"} {
		testkit.WriteFile(t, filepath.Join(os.Getenv("PATH"), program), "#!/bin/sh\n", 0o755)
	}
	for _, name := range []string{"CORE", "RAG"} {
		program := filepath.Join(t.TempDir(), name)
		testkit.WriteFile(t, program, "#!/bin/sh\n", 0o755)
		t.Setenv("DENDRITE_DENDRITE_"+name+"_BIN", program)
	}
	_, err := bootstrap.NewPreparer().Prepare(t.Context(), bootstrap.PrepareOptions{ProjectPath: o.Root, SyncSkills: true})
	testkit.Check(t, err)
	for _, c := range Doctor(t.Context(), o).Checks {
		testkit.Equal(t, c.Name+" ("+c.Detail+")", c.Status, OK)
	}
}

func TestTheCanvasAddressMayBeBroken(t *testing.T) {
	o := connected(t)
	o.Canvas = "http://[bad"
	_, c := check(t, o, "interactive penpot")
	wants(t, c, Warning, "does not answer", "official_penpot")
}

func TestTheReportReadsAsText(t *testing.T) {
	var out strings.Builder
	Report{Checks: []Check{
		{Name: "service", Status: OK, Detail: "Penpot answers"},
		{Name: "hook", Status: Warning, Detail: "not installed", Fix: "dendrite soma prepare"},
		{Name: "token", Status: Failed, Detail: "refused", Fix: "a new one"},
	}, Limits: []string{"no SVG"}}.WriteText(&out)
	testkit.Equal(t, "report", out.String(), "[✓] service: Penpot answers\n[!] hook: not installed\n    fix: dendrite soma prepare\n"+
		"[✗] token: refused\n    fix: a new one\n\nKnown limits:\n  - no SVG\n")
}

// The link may name any host, also one that wants the token. Only the Penpot of the environment gets it.
func TestTheHostOfTheLinkIsNeverContacted(t *testing.T) {
	scratch(t)
	var asked atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
	defer other.Close()
	_, err := Connect(t.Context(), other.URL+"/#/workspace?file-id="+penpottest.Unknown)
	testkit.Contains(t, errText(err), "there is no file with this id", "for a file on another Penpot set PENPOT_BACKEND_URL")
	testkit.Build(t, func() (*File, error) {
		return Connect(t.Context(), other.URL+"/#/workspace?file-id="+penpottest.Scratch)
	})
	testkit.Equal(t, "requests to the host of the link", asked.Load(), int32(0))
}

func TestATokenThatPenpotRepeatsIsNotShown(t *testing.T) {
	o := connected(t)
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"type":"internal","hint":"request had ` + r.Header.Get("Authorization") + `"}`))
	}))
	defer echo.Close()
	t.Setenv(rpc.BaseURLEnv, echo.URL)
	_, err := Connect(t.Context(), fileURL)
	testkit.Contains(t, errText(err), "request had Token [token]")
	testkit.NotContains(t, errText(err), penpottest.Token)
	var out strings.Builder
	rep := Doctor(t.Context(), o)
	rep.WriteText(&out)
	testkit.Contains(t, out.String(), "[✗] token:", "[token]")
	testkit.NotContains(t, out.String(), penpottest.Token)
}

func TestBrowserTestsFollowTheChosenLauncher(t *testing.T) {
	o := scratch(t)
	testkit.WriteFile(t, filepath.Join(os.Getenv("PATH"), "npx"), "#!/bin/sh\n", 0o755)
	for setting, detail := range map[string]string{"": "npx starts them", "npx": "npx starts them", "bun": "optional: " + npmlauncher.Env, "yarn": `"yarn" is unknown`} {
		t.Setenv(npmlauncher.Env, setting)
		_, c := check(t, o, "browser tests")
		testkit.Contains(t, c.Detail, detail)
		testkit.Equal(t, "ok with "+setting, c.Status == OK, detail == "npx starts them")
	}
}
