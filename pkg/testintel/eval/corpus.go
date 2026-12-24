package eval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/sidecar"
)

// specNamespace holds the specs themselves; a step binds to helpers, never to a spec.
const specNamespace = "test_specs"

// skipDirs are the directories the gold set's miner skips too.
var skipDirs = []string{"node_modules", "target", ".git", "dist", "coverage", "vendor", ".loom", ".dendrite", "dendrite-work"}

// langOf maps a gold set language and a file extension to the extractor's language.
var langOf = map[string]map[string]string{
	"go":   {".go": "go"},
	"rust": {".rs": "rust"},
	"ts":   {".ts": "typescript", ".tsx": "tsx"},
}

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
// languages langs. A file the extractor cannot parse has none; a missing extractor is an error.
func LoadPool(ctx context.Context, core *coreclient.Client, repo, root string, langs []string) (*Pool, error) {
	var helpers []coreclient.TestChunk
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && path != root && slices.Contains(skipDirs, d.Name()):
			return filepath.SkipDir
		case !d.Type().IsRegular() || extractorLang(langs, path) == "":
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		found, err := fileHelpers(ctx, core, extractorLang(langs, path), path, filepath.ToSlash(rel))
		helpers = append(helpers, found...)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("reading the helpers of %s: %w", repo, err)
	}
	if len(helpers) == 0 {
		return nil, fmt.Errorf("%s (%s) has no test helpers to bind to", repo, root)
	}
	return newPool(repo, helpers), nil
}

func fileHelpers(ctx context.Context, core *coreclient.Client, lang, path, rel string) ([]coreclient.TestChunk, error) {
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	chunks, err := core.ExtractTests(ctx, lang, rel, string(source))
	var refused *sidecar.RPCError
	if errors.As(err, &refused) && refused.Code != methodNotFound {
		return nil, nil
	}
	return slices.DeleteFunc(chunks, func(c coreclient.TestChunk) bool { return c.Namespace == specNamespace }), err
}

// methodNotFound is JSON-RPC's code for a sidecar that predates a method.
const methodNotFound = -32601

func extractorLang(langs []string, path string) string {
	if strings.HasSuffix(path, ".d.ts") {
		return ""
	}
	for _, l := range langs {
		if ext := langOf[l][filepath.Ext(path)]; ext != "" {
			return ext
		}
	}
	return ""
}
