package eval

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"Dendrite/pkg/llmchat"
	"Dendrite/pkg/sidecar"
	"Dendrite/pkg/testintel/models"
	"Dendrite/pkg/testkit"
)

// TestMeterStopsAfterAnAnswerWithoutAPrice treats an unknown price as the whole budget.
func TestMeterStopsAfterAnAnswerWithoutAPrice(t *testing.T) {
	g := serveGateway(t, map[string][]string{"flash": {oneStep}})
	g.price = ""
	chat, j := g.chatWith("flash", true, 0.5), journalIn(t)
	_, err := chat.Decompose(context.Background(), j, "log in")
	testkit.Check(t, err)
	testkit.Equal(t, "spent", f3(chat.Meter.Spent), "0.500")
	_, err = chat.Decompose(context.Background(), j, "log out")
	testkit.Contains(t, err.Error(), "spending limit")
	testkit.Equal(t, "calls", g.asked["flash"], 1)
}

// TestMeterEstimatesAnUnpricedAnswer uses the list price and allows for thinking the gateway does not report.
func TestMeterEstimatesAnUnpricedAnswer(t *testing.T) {
	g := serveGateway(t, map[string][]string{"flash": {oneStep}})
	g.price = "0.0"
	chat, in, out := g.chatWith("flash", true, 1), 0.001, 0.0001
	chat.Served.ModelInfo.InputCostPerToken, chat.Served.ModelInfo.OutputCostPerToken = &in, &out
	_, err := chat.Decompose(context.Background(), journalIn(t), "log in")
	testkit.Check(t, err)
	testkit.Equal(t, "10 tokens in, 5 and the allowance out", fmt.Sprintf("%.4f", chat.Meter.Spent), "0.2105")
}

// TestMeterCountsAReplyWithoutAnAnswer charges a successful reply that holds no answer: the provider billed it.
func TestMeterCountsAReplyWithoutAnAnswer(t *testing.T) {
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5}}`)
	}))
	t.Cleanup(empty.Close)
	in, out := 0.001, 0.0001
	chat := (&gatewayServer{URL: empty.URL}).chatWith("flash", true, 0.2)
	chat.Served.ModelInfo.InputCostPerToken, chat.Served.ModelInfo.OutputCostPerToken = &in, &out
	_, err := chat.Decompose(context.Background(), journalIn(t), "log in")
	testkit.Contains(t, err.Error(), "the gateway sent no answer")
	testkit.Equal(t, "spent", fmt.Sprintf("%.4f", chat.Meter.Spent), "0.2105")
}

// TestChatFailuresAreNotJournaled covers a refused call, an unreachable gateway and a body cut short.
func TestChatFailuresAreNotJournaled(t *testing.T) {
	cut := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("{"))
	}))
	t.Cleanup(cut.Close)
	g := serveGateway(t, nil)
	for name, tc := range map[string]struct{ url, want string }{
		"http error":  {g.URL, "500"},
		"unreachable": {"http://127.0.0.1:1", "connect"},
		"cut short":   {cut.URL, "EOF"},
	} {
		chat, j := g.chatWith("flash", true, 1), journalIn(t)
		chat.Gateway = llmchat.Client{URL: tc.url + "/v1/chat/completions"}
		_, err := chat.Decompose(context.Background(), j, "log in")
		if err == nil {
			t.Fatalf("%s: no error", name)
		}
		testkit.Contains(t, err.Error(), tc.want)
		testkit.Equal(t, name+" journal", len(j.seen), 0)
	}
	_, err := g.chatWith("flash", true, 1).Decompose(context.Background(), journalIn(t), " ")
	testkit.Contains(t, err.Error(), "description is empty")
}

// TestResolveMatrix takes the ladder's local model, each engine model once, and the cheapest paid one.
func TestResolveMatrix(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("DENDRITE_HOME", t.TempDir())
	serveGateway(t, nil)
	resolve := func(opts models.Options, extra ...string) (Matrix, error) {
		opts.Locator, opts.SharedDir = &sidecar.Locator{}, t.TempDir()
		return ResolveMatrix(context.Background(), opts, extra, &Meter{}, time.Second)
	}
	m, err := resolve(models.Options{}, "local-alias", "local-other")
	testkit.Check(t, err)
	testkit.Equal(t, "local models", len(m.Local), 2)
	testkit.Equal(t, "ladder's choice", m.Local[0].Model, "local-coder")
	testkit.Equal(t, "extra model", m.Local[1].Model, "local-other")
	testkit.Equal(t, "paid model", m.Paid.Model, "flash")
	m, err = resolve(models.Options{Offline: true})
	testkit.Check(t, err)
	testkit.Equal(t, "offline has no paid model", m.Paid == nil, true)
	if _, err = resolve(models.Options{}, "gone"); err == nil {
		t.Error("an alias the gateway does not serve must fail")
	}
	m, err = resolve(models.Options{Offline: true}, "flash")
	if err == nil {
		t.Fatal("a paid alias must not be measured as a local model, where no limit holds")
	}
	testkit.Contains(t, err.Error(), `"flash" is not a free model on a local engine`)
	testkit.Equal(t, "local models without the paid alias", len(m.Local), 1)
	t.Setenv("LITELLM_PROXY_URL", "http://127.0.0.1:1")
	if _, err = resolve(models.Options{}); err == nil {
		t.Error("an unreachable gateway must fail")
	}
}
