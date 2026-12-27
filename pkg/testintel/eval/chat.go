package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"Dendrite/pkg/llmchat"
	"Dendrite/pkg/rag"
	"Dendrite/pkg/testintel/models"
)

// ErrSpendLimit stops a paid model before the call that would follow the spending limit.
var ErrSpendLimit = errors.New("the spending limit is reached")

// costHeader is where the LiteLLM gateway reports what a call cost, in US dollars.
const costHeader = "X-Litellm-Response-Cost"

// Meter adds up what the paid models cost, answers kept in the journal included, and enforces the limit.
type Meter struct {
	// Limit is the most to spend, in US dollars.
	Limit float64
	// Spent is the total so far.
	Spent float64

	counted map[string]bool
}

// count adds the cost of the answer journaled under key, once however often the answer is used again.
func (m *Meter) count(key string, usd float64) {
	if m.counted == nil {
		m.counted = map[string]bool{}
	}
	if !m.counted[key] {
		m.counted[key] = true
		m.Spent += usd
	}
}

// Chat is a gateway model under measurement.
type Chat struct {
	Model string
	// Served is the gateway's entry for the model: the engine and the name behind the alias.
	Served rag.GatewayModel
	// Paid models are held to the meter's limit.
	Paid bool
	// Gateway carries the endpoint and the key.
	Gateway llmchat.Client
	Meter   *Meter
	// Timeout bounds one call.
	Timeout time.Duration
}

// label names the model for the report: the gateway's alias and the engine model behind it.
func (c Chat) label() string {
	if c.Served.LiteLLMParams.Model == "" {
		return c.Model
	}
	return c.Model + " (" + c.Served.LiteLLMParams.Model + ")"
}

// Usage is what one or more calls consumed.
type Usage struct {
	Calls     int     `json:"calls"`
	TokensIn  int     `json:"tokens_in"`
	TokensOut int     `json:"tokens_out"`
	USD       float64 `json:"usd"`
	MS        float64 `json:"ms"`
}

// tap is an HTTP transport that records the answers and usage of a model's calls.
type tap struct {
	chat    Chat
	answers []string
	usage   Usage
	// failed is the last call that brought no answer, if any.
	failed error
}

// client is the gateway client for the model, with its calls recorded by the returned tap.
func (c Chat) client() (llmchat.Client, *tap) {
	t := &tap{chat: c}
	out := c.Gateway
	out.Model, out.HTTP = c.Model, &http.Client{Transport: t, Timeout: c.Timeout}
	return out, t
}

// RoundTrip sends one call, refusing a paid one once the limit is reached.
func (t *tap) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.chat.Paid && t.chat.Meter.Spent >= t.chat.Meter.Limit {
		t.failed = ErrSpendLimit
		return nil, ErrSpendLimit
	}
	start := time.Now()
	resp, body, err := send(req)
	if err != nil {
		t.failed = err
		return nil, err
	}
	t.record(resp, body, time.Since(start))
	return resp, nil
}

// send performs the request and reads the whole body, which the response still carries for the caller.
func send(req *http.Request) (*http.Response, []byte, error) {
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, body, err
}

// hiddenTokens is what an unpriced answer is assumed to have spent on thinking that the gateway does not report. It is
// high on purpose: the limit must hold although the real number is unknown.
const hiddenTokens = 2000

// estimate prices an answer the gateway reported no cost for, at the model's list price. Without one, the answer takes
// what is left of the limit, so it is the last.
func (c Chat) estimate(in, out int) float64 {
	price := c.Served.ModelInfo
	if price.InputCostPerToken == nil || price.OutputCostPerToken == nil {
		return max(c.Meter.Limit-c.Meter.Spent, 0)
	}
	return float64(in)**price.InputCostPerToken + float64(out+hiddenTokens)**price.OutputCostPerToken
}

func (t *tap) record(resp *http.Response, body []byte, took time.Duration) {
	var chat struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			In  int `json:"prompt_tokens"`
			Out int `json:"completion_tokens"`
		} `json:"usage"`
	}
	t.failed = nil
	if json.Unmarshal(body, &chat) != nil || len(chat.Choices) == 0 {
		t.failed = errors.New("the gateway sent no answer: " + resp.Status)
	} else {
		t.answers = append(t.answers, chat.Choices[0].Message.Content)
	}
	t.usage.Calls++
	t.usage.TokensIn += chat.Usage.In
	t.usage.TokensOut += chat.Usage.Out
	t.usage.MS += float64(took.Milliseconds())
	if !t.chat.Paid {
		return
	}
	usd, _ := strconv.ParseFloat(resp.Header.Get(costHeader), 64)
	if usd <= 0 && resp.StatusCode == http.StatusOK { // billed, also when it holds no answer
		usd = t.chat.estimate(chat.Usage.In, chat.Usage.Out)
	}
	t.usage.USD += usd
	t.chat.Meter.Spent += usd
}

// Matrix is the chat models an evaluation measures.
type Matrix struct {
	// Local are the ladder's local choice, then the extra aliases, each engine model once.
	Local []Chat
	// Paid is the ladder's first paid model; nil when none is served or allowed.
	Paid *Chat
}

// ResolveMatrix picks the models from what the gateway serves. An alias it does not serve is an
// error, and so is a local one that could cost money: no limit holds for local models.
func ResolveMatrix(ctx context.Context, opts models.Options, extra []string, meter *Meter, timeout time.Duration) (Matrix, error) {
	var m Matrix
	served, err := rag.GatewayModels(ctx, opts.Key)
	if err != nil {
		return m, fmt.Errorf("asking the gateway for its models: %w", err)
	}
	gateway := llmchat.Gateway(".")
	gateway.Key = opts.Key
	engines := map[string]bool{}
	add := func(alias string, paid bool) error {
		i := slices.IndexFunc(served, func(g rag.GatewayModel) bool { return g.ModelName == alias })
		if i < 0 {
			return fmt.Errorf("the gateway does not serve %q", alias)
		}
		if !paid && !served[i].FreeLocal() {
			return fmt.Errorf("%q is not a free model on a local engine; a paid one is measured on the gateway rung only", alias)
		}
		c := Chat{Model: alias, Served: served[i], Paid: paid, Gateway: gateway, Meter: meter, Timeout: timeout}
		if paid {
			m.Paid = &c
		} else if engine := c.Served.LiteLLMParams.Model; !engines[engine] {
			engines[engine] = true
			m.Local = append(m.Local, c)
		}
		return nil
	}
	local, paid := ladderModels(models.Resolve(ctx, models.Generate, opts))
	var errs []error
	for _, alias := range append(local, extra...) {
		errs = append(errs, add(alias, false))
	}
	for _, alias := range paid {
		errs = append(errs, add(alias, true))
	}
	return m, errors.Join(errs...)
}

// ladderModels splits a ladder into its local models and its first paid one.
func ladderModels(ladder []models.Candidate) (local, paid []string) {
	for _, c := range ladder {
		switch {
		case c.Rung == models.RungLocal:
			local = append(local, c.Model)
		case c.Rung == models.RungGateway && len(paid) == 0:
			paid = append(paid, c.Model)
		}
	}
	return local, paid
}
