package eval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/testintel/index"
)

// Pool is the test helpers of one repository: what a step of that repository can be bound to.
type Pool struct {
	Repo    string `json:"repo"`
	Helpers int    `json:"helpers"`

	chunks []coreclient.TestChunk
	// id names the content, so an answer is reused only for the same helpers.
	id string
}

func newPool(repo string, chunks []coreclient.TestChunk) *Pool {
	raw, _ := json.Marshal(chunks)
	sum := sha256.Sum256(raw)
	return &Pool{Repo: repo, Helpers: len(chunks), chunks: chunks, id: hex.EncodeToString(sum[:8])}
}

// LoadPool extracts the helpers of the repository checked out at root, reading the files of the gold set
// languages langs.
func LoadPool(ctx context.Context, core *coreclient.Client, repo, root string, langs []string) (*Pool, error) {
	found, err := index.Extract(ctx, core, root, langs)
	if err != nil {
		return nil, fmt.Errorf("reading the helpers of %s: %w", repo, err)
	}
	// A step binds to helpers, never to a spec.
	helpers := slices.DeleteFunc(found.Chunks, func(c coreclient.TestChunk) bool { return c.Namespace == index.Specs })
	if len(helpers) == 0 {
		return nil, fmt.Errorf("%s (%s) has no test helpers to bind to", repo, root)
	}
	return newPool(repo, helpers), nil
}
