// Package index fills and searches the test namespaces of Test Intelligence (DEN-958): it extracts the test
// helpers, specs and fixtures of a repository with dendrite-core's `extract.tests` and stores them in the
// repository's dendrite-rag index, where `dendrite test plan` binds steps to them.
package index

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/rag"
	"Dendrite/pkg/sidecar"
	"Dendrite/pkg/testintel/bind"
)

// The test namespaces of a repository's index.
const (
	Helpers  = "test_helpers"
	Specs    = "test_specs"
	Fixtures = "e2e_fixtures"
)

// Namespaces lists the test namespaces, which `dendrite rag search --corpus` takes too.
var Namespaces = []string{Helpers, Specs, Fixtures}

// IsNamespace says whether a corpus is one of the test namespaces.
func IsNamespace(corpus string) bool { return slices.Contains(Namespaces, corpus) }

// Langs are the languages the extractor reads, as Extract takes them.
var Langs = []string{"go", "rust", "ts"}

// skipDirs hold no tests of the repository itself.
var skipDirs = []string{"node_modules", "target", ".git", "dist", "coverage", "vendor", ".loom", ".dendrite", "dendrite-work"}

// langOf maps a language of Langs and a file extension to the extractor's language.
var langOf = map[string]map[string]string{
	"go":   {".go": "go"},
	"rust": {".rs": "rust"},
	"ts":   {".ts": "typescript", ".tsx": "tsx"},
}

// Extraction is what the extractor found in a repository.
type Extraction struct {
	Chunks []coreclient.TestChunk
	// Files counts the files read, Refused those of them the extractor could not parse.
	Files, Refused int
}

// Extract reads the test helpers, specs and fixtures of the repository checked out at root from the files of
// langs. A file the extractor cannot parse has none and is counted; a missing extractor is an error.
func Extract(ctx context.Context, core *coreclient.Client, root string, langs []string) (Extraction, error) {
	var found Extraction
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
		chunks, err := fileChunks(ctx, core, extractorLang(langs, path), path, filepath.ToSlash(rel))
		found.Files++
		if refused(err) {
			found.Refused++
			return nil
		}
		found.Chunks = append(found.Chunks, chunks...)
		return err
	})
	return found, err
}

func fileChunks(ctx context.Context, core *coreclient.Client, lang, path, rel string) ([]coreclient.TestChunk, error) {
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return core.ExtractTests(ctx, lang, rel, string(source))
}

// methodNotFound is JSON-RPC's code for a sidecar that predates a method.
const methodNotFound = -32601

// refused says whether the extractor answered that it cannot read this one file.
func refused(err error) bool {
	var rpc *sidecar.RPCError
	return errors.As(err, &rpc) && rpc.Code != methodNotFound
}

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

// Repo is a repository to index.
type Repo struct {
	Name string `json:"name"`
	Root string `json:"root"`
}

// Report is the outcome for one repository.
type Report struct {
	Repo
	// Namespaces counts the stored chunks of each test namespace.
	Namespaces map[string]int `json:"namespaces"`
	Files      int            `json:"files"`
	Refused    int            `json:"refused"`
	Embedder   string         `json:"embedder_used"`
	MS         int64          `json:"ms"`
	// Error says why the repository was not indexed; its previous index stays.
	Error string `json:"error,omitempty"`
}

// Indexer writes the test namespaces of repositories.
type Indexer struct {
	Core *coreclient.Client
	// Cache holds the bindings to forget when a repository is indexed again.
	Cache *bind.Cache
}

// Index replaces the test namespaces of one repository. A failure is in the report, so one repository never
// stops the others.
func (ix Indexer) Index(ctx context.Context, repo Repo) Report {
	start := time.Now()
	report := Report{Repo: repo, Namespaces: map[string]int{}, Embedder: "none"}
	if err := ix.fill(ctx, &report); err != nil {
		report.Error = err.Error()
	}
	report.MS = time.Since(start).Milliseconds()
	return report
}

func (ix Indexer) fill(ctx context.Context, report *Report) error {
	found, err := Extract(ctx, ix.Core, report.Root, Langs)
	report.Files, report.Refused = found.Files, found.Refused
	if err != nil || len(found.Chunks) == 0 {
		return err
	}
	out := struct {
		Namespaces *map[string]int `json:"namespaces"`
		Embedder   *string         `json:"embedder_used"`
	}{&report.Namespaces, &report.Embedder}
	if err := rag.NewRetriever().TestRAG(ctx, report.Root, "test_rag.index", map[string]any{"chunks": found.Chunks}, &out); err != nil {
		return err
	}
	return ix.Cache.Invalidate(report.Root)
}

// Search looks a query up in one test namespace of the project at dir, best first. It has the shape of a
// synapsesearch.Searcher, so a synapse is searched with it too.
func Search(ctx context.Context, dir, query string, topK int, namespace string) ([]rag.Chunk, error) {
	var out struct {
		Results []bind.Binding `json:"results"`
	}
	params := map[string]any{"steps": []map[string]string{{"id": "q", "text": query}}, "top_k": topK, "namespaces": []string{namespace}}
	if err := rag.NewRetriever().TestRAG(ctx, dir, "test_rag.bind", params, &out); err != nil {
		return nil, err
	}
	var hits []rag.Chunk
	for _, r := range out.Results {
		for _, c := range r.Candidates {
			hits = append(hits, rag.Chunk{FilePath: filepath.Join(dir, c.File), LineStart: c.LineStart, LineEnd: c.LineStart,
				Heading: c.Signature, Score: float32(c.Score)})
		}
	}
	return hits, nil
}
