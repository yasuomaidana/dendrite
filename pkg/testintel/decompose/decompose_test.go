package decompose

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"Dendrite/pkg/llmchat"
	"Dendrite/pkg/llmchat/llmchattest"
	"Dendrite/pkg/testintel/models"
	"Dendrite/pkg/testkit"
)

const (
	description = "Given a registered user, when they log in, then they see the dashboard"
	good        = `{"steps":[{"keyword":"given","action":"open","target":{"kind":"ui","name":"login page"},"expected_assertion":""},` +
		`{"keyword":"then","action":"see","target":{"kind":"ui","name":"dashboard"},"expected_assertion":"the dashboard is shown"}]}`
	chatty = "Sure! Here are the steps:\n```json\n" + good + "\n```"
	bad    = `{"steps":[{"keyword":"maybe","action":"","target":{"kind":"ui","name":"x"},"expected_assertion":""}]}`
)

var ladder = []models.Candidate{
	{Kind: models.Generate, Model: "local-coder", Rung: models.RungLocal},
	{Kind: models.Generate, Model: "gemini-flash", Rung: models.RungGateway},
	{Kind: models.Generate, Model: "rule-splitter", Rung: models.RungDegraded},
}

func TestRun(t *testing.T) {
	tests := []struct {
		name     string
		gateway  func(t *testing.T) *llmchattest.Gateway
		want     models.Result
		steps    int
		requests int
	}{
		{"valid answer", func(t *testing.T) *llmchattest.Gateway { return llmchattest.New(t, good) },
			models.Result{ModelUsed: "local-coder", Rung: models.RungLocal}, 2, 1},
		{"answer wrapped in prose", func(t *testing.T) *llmchattest.Gateway { return llmchattest.New(t, chatty) },
			models.Result{ModelUsed: "local-coder", Rung: models.RungLocal}, 2, 1},
		{"invalid, then repaired", func(t *testing.T) *llmchattest.Gateway { return llmchattest.Sequence(t, bad, good) },
			models.Result{ModelUsed: "local-coder", Rung: models.RungLocal}, 2, 2},
		{"local fails its repair, gateway answers", func(t *testing.T) *llmchattest.Gateway {
			return llmchattest.Sequence(t, bad, "no JSON here", good)
		}, models.Result{ModelUsed: "gemini-flash", Rung: models.RungGateway}, 2, 3},
		{"every model rung fails", func(t *testing.T) *llmchattest.Gateway { return llmchattest.Failing(t, http.StatusTooManyRequests) },
			models.Result{ModelUsed: "rule-splitter", Rung: models.RungDegraded, Degraded: true}, 3, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := tt.gateway(t)
			got, err := Run(context.Background(), description, ladder, Options{Chat: g.Client})
			if err != nil {
				t.Fatal(err)
			}
			if got.Result != tt.want || len(got.Steps) != tt.steps || g.Requests() != tt.requests {
				t.Errorf("Run = %+v with %d steps after %d requests; want %+v, %d steps, %d requests",
					got.Result, len(got.Steps), g.Requests(), tt.want, tt.steps, tt.requests)
			}
		})
	}
}

func TestRunRepairQuotesTheFailure(t *testing.T) {
	g := llmchattest.Sequence(t, bad, good)
	if _, err := Run(context.Background(), description, ladder, Options{Chat: g.Client}); err != nil {
		t.Fatal(err)
	}
	user := g.Last().User
	for _, want := range []string{"Your previous answer was:\n" + bad, `keyword "maybe"`, "action is empty", "Description:\n" + description} {
		if !strings.Contains(user, want) {
			t.Errorf("repair prompt lacks %q:\n%s", want, user)
		}
	}
	if !strings.Contains(g.Last().System, `"expected_assertion"`) {
		t.Error("the system prompt must carry the schema")
	}
}

func TestRunGroundsThePromptInExamples(t *testing.T) {
	tests := []struct {
		name     string
		examples func(context.Context, string) []string
		want     []string
		absent   []string
	}{
		{name: "no sidecar: zero-shot", absent: []string{"Specs already", "---"}},
		{name: "no hit: zero-shot", examples: func(context.Context, string) []string { return nil }, absent: []string{"Specs already"}},
		{name: "at most three examples",
			examples: func(context.Context, string) []string {
				return []string{"spec one", "spec two", "spec three", "spec four"}
			},
			want: []string{"Specs already", "---\nspec one\n", "---\nspec three\n"}, absent: []string{"spec four"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := llmchattest.New(t, good)
			if _, err := Run(context.Background(), description, ladder, Options{Chat: g.Client, Examples: tt.examples}); err != nil {
				t.Fatal(err)
			}
			testkit.Contains(t, g.Last().User, tt.want...)
			testkit.NotContains(t, g.Last().User, tt.absent...)
		})
	}
}

// failsSecond answers the first chat request with bad and every later one with HTTP 500.
func failsSecond(t *testing.T) llmchat.Client {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) > 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": bad}}}})
	}))
	t.Cleanup(srv.Close)
	return llmchat.Client{URL: srv.URL}
}

func TestRunRepairCallFails(t *testing.T) {
	got, err := Run(context.Background(), description, ladder[:1], Options{Chat: failsSecond(t)})
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") || got.Steps != nil {
		t.Errorf("Run = %+v, %v; want the repair's HTTP 500", got, err)
	}
}

func TestRunRejectsAnEmptyDescription(t *testing.T) {
	if _, err := Run(context.Background(), " \n. ", ladder, Options{}); err != ErrEmptyDescription {
		t.Errorf("err = %v, want ErrEmptyDescription", err)
	}
}

func closedGateway(t *testing.T) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	t.Setenv("LITELLM_PROXY_URL", "http://"+addr)
}

func TestDecomposeWithNoModelAllowedSplits(t *testing.T) {
	closedGateway(t)
	got, err := Decompose(context.Background(), description, Options{Models: models.Options{Offline: true, NoLocal: true}})
	if err != nil || !got.Degraded || got.ModelUsed != "rule-splitter" || len(got.Steps) != 3 {
		t.Errorf("Decompose = %+v, %v; want the splitter's 3 steps", got, err)
	}
}

// TestDecomposeSendsTheGatewayKey runs against a gateway that lists and serves models only with its master key,
// as the real one does: without the key every description fell through to the splitter.
func TestDecomposeSendsTheGatewayKey(t *testing.T) {
	const key = "test-master-key"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"data":[{"model_name":"gemini-flash","litellm_params":{"model":"gemini/flash"},` +
				`"model_info":{"mode":"chat","input_cost_per_token":1e-7}}]}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": good}}}})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("LITELLM_PROXY_URL", srv.URL)
	t.Setenv("LITELLM_MASTER_KEY", key)
	got, err := Decompose(context.Background(), description, Options{Models: models.Options{NoLocal: true}})
	if err != nil || got.ModelUsed != "gemini-flash" || got.Rung != models.RungGateway || len(got.Steps) != 2 {
		t.Errorf("Decompose = %+v, %v; want the gateway model's 2 steps", got, err)
	}
}

func TestClientDefaultsToTheGateway(t *testing.T) {
	closedGateway(t)
	c := Options{}.client("gemini-flash")
	if !strings.HasSuffix(c.URL, "/v1/chat/completions") || c.Model != "gemini-flash" || len(c.Schema) == 0 {
		t.Errorf("client = %+v, want the gateway with the model and the schema", c)
	}
	own := Options{Chat: llmchat.Client{URL: "http://x/v1/chat/completions", Key: "k"}}.client("m")
	if own.URL != "http://x/v1/chat/completions" || own.Key != "k" || own.Model != "m" {
		t.Errorf("a given client must be kept: %+v", own)
	}
}
