package eval

import (
	"context"
	"testing"

	"Dendrite/pkg/testkit"
)

func TestUnload(t *testing.T) {
	g := serveGateway(t, nil)
	unload := func(model, base string) error {
		c := g.chatWith("local-coder", false, 0)
		c.Served.LiteLLMParams.Model, c.Served.LiteLLMParams.APIBase = model, base
		return c.Unload()
	}
	testkit.Check(t, unload("ollama/small", g.URL))
	testkit.Equal(t, "unloaded", g.asked["unload small"], 1)
	testkit.Check(t, unload("openai/other", g.URL))
	testkit.Equal(t, "another engine is left alone", g.asked["unload other"], 0)
	if unload("ollama/small", "http://127.0.0.1:1") == nil {
		t.Error("an unreachable server must be reported")
	}
	testkit.Equal(t, "default address", ollamaHost(""), "localhost:11434")
}

// TestDecomposeKeepsAnInvalidAnswer records both answers and no steps: breaking the schema is a result.
func TestDecomposeKeepsAnInvalidAnswer(t *testing.T) {
	g := serveGateway(t, map[string][]string{"local-coder": {"sorry", `{"steps":[]}`}})
	got, err := g.chatWith("local-coder", false, 0).Decompose(context.Background(), journalIn(t), "log in")
	testkit.Check(t, err)
	testkit.Equal(t, "answers", len(got.Answers), 2)
	testkit.Equal(t, "steps", len(got.Steps), 0)
	testkit.Equal(t, "tokens in", got.Usage.TokensIn, 20)
	s := generatorScore("local-coder", []Generated{got, splitRules("log in")}, nil)
	testkit.Equal(t, "valid at first and after repair", f3(s.FirstValid)+" "+f3(s.Valid), "0.500 0.500")
}

// TestPipelineKeepsTheSurestStep binds two steps; only the first one finds a helper.
func TestPipelineKeepsTheSurestStep(t *testing.T) {
	bind := func(_ context.Context, _ *Pool, text string) (Answer, error) {
		return Answer{Confidence: float64(len(text)), MatchedBy: text}, nil
	}
	got, err := pipeline(context.Background(), bind, nil, splitRules("open the long page. log in"))
	testkit.Check(t, err)
	testkit.Equal(t, "surest step", got.MatchedBy, "when open the long page")
	got, _ = pipeline(context.Background(), bind, nil, Generated{})
	testkit.Equal(t, "no steps", got.MatchedBy, "none")
}
