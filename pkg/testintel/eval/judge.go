package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"Dendrite/pkg/llmchat"
)

// judgeWindow is how many recalled helpers the judge orders.
const judgeWindow = 10

const judgeSystem = "You choose which existing test helper a test step should reuse. You get one step and a numbered list of " +
	"helpers. Answer with one JSON object and nothing else: {\"order\": [helper numbers, most useful first], \"confidence\": number}. " +
	"confidence is the probability, from 0 to 1, that a test for this step really calls the first helper of your order; " +
	"use a low one when no helper fits, because then a new helper is written."

// judgeSchema constrains the judge's answer.
var judgeSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["order","confidence"],` +
	`"properties":{"order":{"type":"array","items":{"type":"integer"}},"confidence":{"type":"number"}}}`)

// Judge reorders the first recalled helpers with a chat model, the gateway rung of reranking in the design. A direct
// match or an empty recall needs no judge. An answer that cannot be read keeps the recalled order with confidence 0.
func (c Chat) Judge(ctx context.Context, j *Journal, pool *Pool, text string, recalled Answer) (Answer, error) {
	if recalled.direct() || len(recalled.Hits) == 0 {
		return recalled, nil
	}
	key := strings.Join([]string{"judge", c.Model, pool.id, text}, "|")
	a, err := Once(j, key, func() (Answer, error) {
		client, t := c.client()
		client.Schema = judgeSchema
		content, err := client.Complete(ctx, judgeSystem, judgePrompt(text, recalled.Hits))
		if err != nil {
			return Answer{}, fmt.Errorf("%s: %w", c.Model, err)
		}
		c.Meter.Spent -= t.usage.USD // counted below, as a journaled answer is
		judged := Answer{Embedder: recalled.Embedder, Reranker: c.Model, MS: recalled.MS + t.usage.MS, USD: t.usage.USD}
		judged.Hits, judged.Confidence, judged.MatchedBy = applyOrder(content, recalled.Hits)
		return judged, nil
	})
	if err == nil {
		c.Meter.count(key, a.USD)
	}
	return a, err
}

func judgePrompt(text string, hits []Hit) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Step: %s\n\nHelpers:\n", text)
	for i, h := range hits[:min(len(hits), judgeWindow)] {
		fmt.Fprintf(&b, "%d. %s (%s)\n", i+1, h.Signature, h.File)
	}
	return b.String()
}

// applyOrder puts the judged helpers first and the rest behind them in recall order.
func applyOrder(content string, hits []Hit) ([]Hit, float64, string) {
	var verdict struct {
		Order      []int   `json:"order"`
		Confidence float64 `json:"confidence"`
	}
	obj, err := llmchat.JSON(content, '{', '}')
	if err != nil || json.Unmarshal([]byte(obj), &verdict) != nil {
		return hits, 0, "unreadable"
	}
	taken := map[int]bool{}
	var out []Hit
	for _, n := range verdict.Order {
		if n >= 1 && n <= min(len(hits), judgeWindow) && !taken[n-1] {
			taken[n-1] = true
			out = append(out, hits[n-1])
		}
	}
	for i, h := range hits {
		if !taken[i] {
			out = append(out, h)
		}
	}
	return out, min(max(verdict.Confidence, 0), 1), "judged"
}
