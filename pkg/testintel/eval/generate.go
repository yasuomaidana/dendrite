package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"Dendrite/pkg/inference"
	"Dendrite/pkg/testintel/bind"
	"Dendrite/pkg/testintel/decompose"
	"Dendrite/pkg/testintel/models"
)

// Generated is what Stage 1 made of a description.
type Generated struct {
	// Answers are the model's raw answers: the first one, and the repair when the first was invalid.
	Answers []string `json:"answers"`
	// Steps is empty when the repair was invalid too.
	Steps []decompose.Step `json:"steps"`
	Usage Usage            `json:"usage"`
}

// Decompose asks the model for the steps of text, once. An answer that breaks the schema is a result; a call that
// brings no answer (a timeout, a refused connection, the spending limit) is an error and is asked again next time.
func (c Chat) Decompose(ctx context.Context, j *Journal, text string) (Generated, error) {
	g, err := Once(j, strings.Join([]string{"generate", c.Model, text}, "|"), func() (Generated, error) {
		client, t := c.client()
		ladder := []models.Candidate{{Model: c.Model, Rung: models.RungLocal}}
		res, err := decompose.Run(ctx, text, ladder, decompose.Options{Chat: client})
		if t.failed != nil {
			return Generated{}, fmt.Errorf("%s: %w", c.Model, t.failed)
		}
		if len(t.answers) == 0 {
			return Generated{}, fmt.Errorf("%s: %w", c.Model, err)
		}
		c.Meter.Spent -= t.usage.USD // Decompose adds it back below, as it does for a journaled answer
		return Generated{Answers: t.answers, Steps: res.Steps, Usage: t.usage}, nil
	})
	c.Meter.Spent += g.Usage.USD
	return g, err
}

// splitRules is Stage 1 of the degraded rung; its steps are held to the schema like a model's.
func splitRules(text string) Generated {
	steps := decompose.Split(text)
	raw, _ := json.Marshal(map[string]any{"steps": steps})
	return Generated{Answers: []string{string(raw)}, Steps: steps}
}

// binder ranks the helpers of a pool for one step text.
type binder func(ctx context.Context, pool *Pool, text string) (Answer, error)

// pipeline binds every step of a decomposition and keeps the answer of the step the binder is surest about: a gold
// row names one helper for the whole description. No steps, no helper.
func pipeline(ctx context.Context, b binder, pool *Pool, g Generated) (Answer, error) {
	best := Answer{MatchedBy: "none"}
	for i, s := range g.Steps {
		a, err := b(ctx, pool, bind.StepText(s))
		if err != nil {
			return Answer{}, err
		}
		if i == 0 || a.Confidence > best.Confidence {
			best = a
		}
	}
	return best, nil
}

// Unload asks Ollama to drop the model from memory, so the next one does not share it. A model of another engine is
// left alone.
func (c Chat) Unload(ctx context.Context) error {
	m := c.Served
	engine, name, _ := strings.Cut(m.LiteLLMParams.Model, "/")
	if !strings.HasPrefix(engine, "ollama") {
		return nil
	}
	host := inference.HostAddress(m.LiteLLMParams.APIBase)
	if host == "" {
		host = "localhost:11434"
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	body, _ := json.Marshal(map[string]any{"model": name, "keep_alive": 0})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+host+"/api/generate", bytes.NewReader(body))
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("unloading %s: %w", name, err)
	}
	return resp.Body.Close()
}
