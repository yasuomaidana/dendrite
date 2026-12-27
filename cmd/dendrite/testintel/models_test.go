package testintel

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/cmd/dendrite/internal/clitest"
	"Dendrite/pkg/sidecar"
	"Dendrite/pkg/testintel/models"

	"github.com/spf13/cobra"
)

func TestMain(m *testing.M) { clitest.Main(m) }

var output = clitest.Output(func() *cobra.Command { return NewModelsCmd() })

// isolate hides the machine's sidecars, model tiers and gateway; gatewayUp serves one paid chat model.
func isolate(t *testing.T, gatewayUp bool) {
	t.Helper()
	for _, v := range []string{"HOME", "DENDRITE_HOME", "PATH"} {
		t.Setenv(v, t.TempDir())
	}
	t.Setenv(sidecar.EnvVar(models.SidecarBinary), "")
	t.Setenv("DENDRITE_SHARED_STATE_DIR", t.TempDir())
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gateway := "http://" + l.Addr().String()
	_ = l.Close()
	if gatewayUp {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"data":[{"model_name":"gemini-flash","litellm_params":{"model":"gemini/flash"},` +
				`"model_info":{"mode":"chat","input_cost_per_token":1e-7}}]}`))
		}))
		t.Cleanup(srv.Close)
		gateway = srv.URL
	}
	t.Setenv("LITELLM_PROXY_URL", gateway)
}

func TestModelsTable(t *testing.T) {
	tests := []struct {
		name      string
		gatewayUp bool
		args      []string
		want      []string
		absent    []string
	}{
		{name: "nothing reachable", args: []string{"models"},
			want: []string{"generate  ✗ local    (none reachable)", "generate  ✗ gateway  (none reachable)",
				"generate  ✓ degraded  rule-splitter", "DEGRADED (generate)", "DEGRADED (embed)", "DEGRADED (rerank)"}},
		{name: "gateway serves a paid model", gatewayUp: true, args: []string{"models"},
			want:   []string{"generate    ✓ gateway   gemini-flash   litellm  paid", "rerank      ✓ gateway   gemini-flash", "DEGRADED (embed)"},
			absent: []string{"DEGRADED (generate)", "DEGRADED (rerank)"}},
		{name: "flags skip rungs", gatewayUp: true, args: []string{"models", "--offline", "--no-local"},
			want:   []string{"generate  ✗ local     (skipped)", "generate  ✗ gateway   (skipped)", "DEGRADED (generate)"},
			absent: []string{"gemini-flash"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolate(t, tt.gatewayUp)
			out, code := output(t, tt.args...)
			if code != 0 {
				t.Fatalf("exit %d:\n%s", code, out)
			}
			assertOutput(t, out, tt.want, tt.absent)
		})
	}
}

// assertOutput requires every want line (spacing ignored) and none of absent.
func assertOutput(t *testing.T, out string, want, absent []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(squeeze(out), squeeze(w)) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
	for _, a := range absent {
		if strings.Contains(out, a) {
			t.Errorf("output has %q:\n%s", a, out)
		}
	}
}

// squeeze collapses runs of spaces, so assertions do not depend on tabwriter column widths.
func squeeze(s string) string { return strings.Join(strings.Fields(s), " ") }

func TestModelsJSON(t *testing.T) {
	isolate(t, true)
	t.Cleanup(func() { cli.Globals.JSON = false })
	out, code := output(t, "models", "--no-local", "--json")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	var views []ladderView
	if err := json.Unmarshal([]byte(out), &views); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	got := map[models.Capability]string{}
	for _, v := range views {
		got[v.Capability] = v.Candidates[0].Model
		if v.Degraded != (v.Candidates[0].Rung == models.RungDegraded) {
			t.Errorf("%s: degraded=%v but the first rung is %s", v.Capability, v.Degraded, v.Candidates[0].Rung)
		}
	}
	want := map[models.Capability]string{models.Generate: "gemini-flash", models.Embed: "bm25-only", models.Rerank: "gemini-flash"}
	if len(got) != len(want) {
		t.Fatalf("capabilities = %v, want %v", got, want)
	}
	for c, m := range want {
		if got[c] != m {
			t.Errorf("%s first candidate = %q, want %q", c, got[c], m)
		}
	}
}

func TestModelsRejectsArgs(t *testing.T) {
	isolate(t, false)
	clitest.UsageErrors(output)(t, [][]string{{"models", "extra"}})
}

// brokenWriter fails every write, like a closed pipe.
type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestModelsReportsAWriteFailure(t *testing.T) {
	isolate(t, false)
	if err := runModels(context.Background(), brokenWriter{}, models.Options{Offline: true, NoLocal: true}); err == nil {
		t.Error("a failed write must be reported")
	}
}
