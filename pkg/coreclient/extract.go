package coreclient

import "context"

// TestChunk is one test helper or spec that `extract.tests` found (dendrite-core proto/test_extract.json); the
// dendrite-rag sidecar's `test_rag.index` takes the same shape.
type TestChunk struct {
	Symbol     string `json:"symbol"`
	Kind       string `json:"kind"`
	Signature  string `json:"signature"`
	Doc        string `json:"doc"`
	ImportPath string `json:"import_path"`
	File       string `json:"file"`
	LineStart  int    `json:"line_start"`
	LineEnd    int    `json:"line_end"`
	Lang       string `json:"lang"`
	Namespace  string `json:"namespace"`
}

// ExtractTests lists the test helpers and specs of one source file; path is what the chunks name as their file.
func (c *Client) ExtractTests(ctx context.Context, lang, path, source string) ([]TestChunk, error) {
	var res struct {
		Chunks []TestChunk `json:"chunks"`
	}
	params := map[string]string{"lang": lang, "path": path, "source": source}
	if err := c.call(ctx, "extract.tests", params, &res); err != nil {
		return nil, err
	}
	return res.Chunks, nil
}
