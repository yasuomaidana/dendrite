package decompose

import (
	"context"
	"errors"

	"Dendrite/pkg/dotenv"
	"Dendrite/pkg/llmchat"
	"Dendrite/pkg/testintel/models"
)

// Options configure a decomposition.
type Options struct {
	// Models narrows the fallback ladder (--offline, --no-local).
	Models models.Options
	// Chat is the gateway client; each candidate is asked through it with its own model. The zero value
	// means llmchat.Gateway(".").
	Chat llmchat.Client
	// Examples retrieves up to three specs of the project that look like the description (the test_specs
	// namespace). Nil, or no hit, means a zero-shot prompt.
	Examples func(ctx context.Context, description string) []string
}

// ErrEmptyDescription is returned for a description with no text.
var ErrEmptyDescription = errors.New("decompose: the description is empty")

// Decompose breaks description into typed steps with the first rung of the generate ladder that answers. The
// gateway lists its models only with its master key, which is looked up when opts.Models has none.
func Decompose(ctx context.Context, description string, opts Options) (Result, error) {
	if opts.Models.Key == "" {
		opts.Models.Key = dotenv.Lookup(".", "LITELLM_MASTER_KEY")
	}
	return Run(ctx, description, models.Resolve(ctx, models.Generate, opts.Models), opts)
}

// Run is Decompose over a given ladder.
func Run(ctx context.Context, description string, ladder []models.Candidate, opts Options) (Result, error) {
	if len(Split(description)) == 0 {
		return Result{}, ErrEmptyDescription
	}
	var examples []string
	if opts.Examples != nil {
		examples = opts.Examples(ctx, description)
	}
	user := userPrompt(description, examples)
	steps, res, err := models.Try(ctx, ladder, func(ctx context.Context, c models.Candidate) ([]Step, error) {
		if c.Rung == models.RungDegraded {
			return Split(description), nil
		}
		return generate(ctx, opts.client(c.Model), user)
	})
	return Result{Steps: steps, Result: res}, err
}

// client is the gateway client for model, asking for schema-constrained output.
func (o Options) client(model string) llmchat.Client {
	c := o.Chat
	if c.URL == "" {
		c = llmchat.Gateway(".")
	}
	c.Model = model
	c.Schema = Schema
	return c
}

// generate asks the model, validates its answer and repairs it once.
func generate(ctx context.Context, c llmchat.Client, user string) ([]Step, error) {
	answer, err := c.Complete(ctx, systemPrompt(), user)
	if err != nil {
		return nil, err
	}
	steps, verr := parse(answer)
	if verr == nil {
		return steps, nil
	}
	answer, err = c.Complete(ctx, systemPrompt(), repairPrompt(user, answer, verr))
	if err != nil {
		return nil, err
	}
	return parse(answer)
}

// parse cuts the JSON object out of an answer and validates it.
func parse(answer string) ([]Step, error) {
	obj, err := llmchat.JSON(answer, '{', '}')
	if err != nil {
		return nil, err
	}
	return Validate(obj)
}
