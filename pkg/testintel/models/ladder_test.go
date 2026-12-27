package models

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"Dendrite/pkg/sidecar"
)

// served is one /v1/model/info entry of the LiteLLM stand-in.
type served struct {
	name, backend, mode string
	cost                *float64
	local               bool // api_base points at the local engine
}

func price(v float64) *float64 { return &v }

var catalog = []served{
	{name: "local-coder", backend: "ollama/qwen2.5-coder:7b", mode: "chat", cost: price(0), local: true},
	{name: "local-qwen", backend: "ollama/qwen3:4b", mode: "chat", cost: price(0), local: true},
	{name: "claude-opus", backend: "anthropic/claude-opus", mode: "chat", cost: price(1.5e-5)},
	{name: "copilot-sonnet", backend: "github_copilot/claude-sonnet", mode: "chat", cost: price(3e-6)},
	{name: "gemini-flash", backend: "gemini/gemini-flash", cost: price(1e-7)},
	{name: "text-embed", backend: "openai/text-embedding-3-small", mode: "embedding", cost: price(2e-8)},
	{name: "ada-embed", backend: "openai/text-embedding-ada-002", mode: "embedding", cost: price(2e-8)}, // same price: name order
	{name: "nomic-embed", backend: "ollama/nomic-embed-text", mode: "embedding", cost: price(0), local: true},
	{name: "unpriced", backend: "openai/whatever", mode: "chat"},
}

// closedAddr is a TCP address nothing listens on.
func closedAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	return addr
}

// startGateway serves catalog as LiteLLM's /v1/model/info; local engines are reachable when localUp.
func startGateway(t *testing.T, localUp bool) {
	t.Helper()
	srv := httptest.NewServer(nil)
	t.Cleanup(srv.Close)
	engine := srv.URL
	if !localUp {
		engine = "http://" + closedAddr(t)
	}
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/model/info" {
			http.NotFound(w, r)
			return
		}
		var data []map[string]any
		for _, m := range catalog {
			params := map[string]any{"model": m.backend}
			if m.local {
				params["api_base"] = engine
			}
			data = append(data, map[string]any{
				"model_name": m.name, "litellm_params": params,
				"model_info": map[string]any{"mode": m.mode, "input_cost_per_token": m.cost},
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	})
	t.Setenv("LITELLM_PROXY_URL", srv.URL)
}

// isolate points the tiers, the cooldowns and the sidecar lookup at temporary state.
func isolate(t *testing.T, sidecarPresent bool) Options {
	t.Helper()
	t.Setenv("DENDRITE_HOME", t.TempDir())
	t.Setenv("DENDRITE_LOCAL_CHAT_MODEL", "")
	t.Setenv("DENDRITE_LOCAL_CHAT_MODEL_TESTINTEL", "")
	t.Setenv("LITELLM_PROXY_URL", "http://"+closedAddr(t))
	t.Setenv(sidecar.EnvVar(SidecarBinary), "")
	if sidecarPresent {
		bin := filepath.Join(t.TempDir(), SidecarBinary)
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv(sidecar.EnvVar(SidecarBinary), bin)
	}
	notOnPath := func(string) (string, error) { return "", errors.New("not on PATH") }
	return Options{SharedDir: t.TempDir(), Locator: &sidecar.Locator{LookPath: notOnPath}}
}

func coolCopilot(t *testing.T, dir string) {
	t.Helper()
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	if err := os.WriteFile(filepath.Join(dir, "_providers.json"), []byte(`{"copilot":"`+until+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestResolve(t *testing.T) {
	tests := []struct {
		name      string
		gateway   bool // the LiteLLM stand-in runs
		localUp   bool
		sidecar   bool
		offline   bool
		noLocal   bool
		cooling   bool   // copilot is cooling down
		tierModel string // DENDRITE_LOCAL_CHAT_MODEL_TESTINTEL
		c         Capability
		want      []string // rung/model
	}{
		{name: "local up, gateway up", gateway: true, localUp: true, c: Generate,
			want: []string{"local/local-coder", "gateway/gemini-flash", "gateway/copilot-sonnet", "gateway/claude-opus", "degraded/rule-splitter"}},
		{name: "local down, gateway up", gateway: true, c: Generate,
			want: []string{"gateway/gemini-flash", "gateway/copilot-sonnet", "gateway/claude-opus", "degraded/rule-splitter"}},
		{name: "all down", c: Generate, want: []string{"degraded/rule-splitter"}},
		{name: "offline", gateway: true, localUp: true, offline: true, c: Generate,
			want: []string{"local/local-coder", "degraded/rule-splitter"}},
		{name: "no local", gateway: true, localUp: true, noLocal: true, c: Generate,
			want: []string{"gateway/gemini-flash", "gateway/copilot-sonnet", "gateway/claude-opus", "degraded/rule-splitter"}},
		{name: "offline and no local", gateway: true, localUp: true, offline: true, noLocal: true, c: Generate,
			want: []string{"degraded/rule-splitter"}},
		{name: "copilot cooling down", gateway: true, cooling: true, c: Generate,
			want: []string{"gateway/gemini-flash", "gateway/claude-opus", "degraded/rule-splitter"}},
		{name: "testintel tier model served", gateway: true, localUp: true, tierModel: "qwen3:4b", c: Generate,
			want: []string{"local/local-qwen", "gateway/gemini-flash", "gateway/copilot-sonnet", "gateway/claude-opus", "degraded/rule-splitter"}},
		{name: "testintel tier model not served", gateway: true, localUp: true, tierModel: "llama3:70b", c: Generate,
			want: []string{"local/local-coder", "gateway/gemini-flash", "gateway/copilot-sonnet", "gateway/claude-opus", "degraded/rule-splitter"}},
		{name: "embed with sidecar", gateway: true, sidecar: true, c: Embed,
			want: []string{"local/auto", "gateway/ada-embed", "gateway/text-embed", "degraded/bm25-only"}},
		{name: "embed without sidecar", gateway: true, c: Embed,
			want: []string{"gateway/ada-embed", "gateway/text-embed", "degraded/bm25-only"}},
		{name: "rerank with sidecar, gateway down", sidecar: true, c: Rerank,
			want: []string{"local/auto", "degraded/no-rerank"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := isolate(t, tt.sidecar)
			if tt.gateway {
				startGateway(t, tt.localUp)
			}
			if tt.cooling {
				coolCopilot(t, opts.SharedDir)
			}
			t.Setenv("DENDRITE_LOCAL_CHAT_MODEL_TESTINTEL", tt.tierModel)
			opts.Offline, opts.NoLocal = tt.offline, tt.noLocal
			if got := ladderNames(t, tt.c, opts); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Resolve(%s) =\n  %v\nwant\n  %v", tt.c, got, tt.want)
			}
		})
	}
}

// ladderNames resolves c and names each candidate rung/model, checking every candidate's kind.
func ladderNames(t *testing.T, c Capability, opts Options) []string {
	t.Helper()
	var got []string
	for _, cand := range Resolve(context.Background(), c, opts) {
		if cand.Kind != c {
			t.Errorf("candidate %s has kind %s, want %s", cand.Model, cand.Kind, c)
		}
		got = append(got, string(cand.Rung)+"/"+cand.Model)
	}
	return got
}

func TestResolveCandidateFields(t *testing.T) {
	opts := isolate(t, true)
	startGateway(t, true)
	cands := Resolve(context.Background(), Generate, opts)
	want := map[Rung]Candidate{
		RungLocal:    {Kind: Generate, Model: "local-coder", Engine: "ollama", CostClass: CostFree, Rung: RungLocal},
		RungGateway:  {Kind: Generate, Model: "gemini-flash", Engine: "litellm", CostClass: CostPaid, Rung: RungGateway},
		RungDegraded: {Kind: Generate, Model: "rule-splitter", Engine: "builtin", CostClass: CostNone, Rung: RungDegraded},
	}
	seen := map[Rung]bool{}
	for _, c := range cands {
		if seen[c.Rung] {
			continue
		}
		seen[c.Rung] = true
		if c != want[c.Rung] {
			t.Errorf("first %s candidate = %+v, want %+v", c.Rung, c, want[c.Rung])
		}
	}
	emb := Resolve(context.Background(), Embed, opts)[0]
	if emb != (Candidate{Kind: Embed, Model: "auto", Engine: SidecarBinary, CostClass: CostFree, Rung: RungLocal}) {
		t.Errorf("local embed candidate = %+v", emb)
	}
}

func TestOptionsDefaults(t *testing.T) {
	t.Setenv("DENDRITE_HOME", t.TempDir())
	t.Setenv(sidecar.EnvVar("dendrite-testintel-absent"), "")
	if d := time.Since(Options{}.now()); d < 0 || d > time.Minute {
		t.Errorf("default clock is off by %s", d)
	}
	fixed := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	if (Options{Now: func() time.Time { return fixed }}).now() != fixed {
		t.Error("the injected clock was not used")
	}
	if _, err := (Options{}).locate("dendrite-testintel-absent"); !errors.Is(err, sidecar.ErrNotFound) {
		t.Errorf("default locator found a binary that does not exist: %v", err)
	}
}
