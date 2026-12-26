package eval

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"Dendrite/pkg/rag"
	"Dendrite/pkg/testintel/bind"
)

// ErrUnavailable means a rung's model did not answer, so the rung cannot be measured on this machine.
var ErrUnavailable = errors.New("rung unavailable")

// recallK is the cutoff of the recall target and the number of candidates production asks for.
const recallK = 25

// allHits asks for every helper, to see the whole ranking and not only its first 25.
const allHits = 1000

// arm is one way to run the sidecar: which embedder and reranker it loads, and how many candidates it returns.
type arm struct {
	name, embed, rerank string
	topK                int
}

var (
	bm25Arm   = arm{name: "bm25", embed: "none", rerank: "none", topK: allHits}
	hybridArm = arm{name: "hybrid", embed: "candle", rerank: "none", topK: allHits}
	localArm  = arm{name: "local", embed: "candle", rerank: "candle", topK: recallK}
)

// Hit is a candidate helper, best first in an Answer.
type Hit struct {
	Symbol    string  `json:"symbol"`
	File      string  `json:"file"`
	Signature string  `json:"signature,omitempty"`
	Score     float64 `json:"score"`
}

// Answer is what one way of binding made of a step.
type Answer struct {
	Hits       []Hit   `json:"hits"`
	Confidence float64 `json:"confidence"`
	MatchedBy  string  `json:"matched_by"`
	Embedder   string  `json:"embedder,omitempty"`
	Reranker   string  `json:"reranker,omitempty"`
	MS         float64 `json:"ms"`
	USD        float64 `json:"usd,omitempty"`
}

// Rank is the position of a helper among the hits, from 1; 0 when it is absent.
func (a Answer) Rank(symbol, file string) int {
	for i, h := range a.Hits {
		if h.Symbol == symbol && h.File == file {
			return i + 1
		}
	}
	return 0
}

// direct reports a match with a helper's own name or text, which needs no ranking.
func (a Answer) direct() bool { return a.MatchedBy == "exact" || a.MatchedBy == "fuzzy" }

// Sidecar binds steps through dendrite-rag, in scratch projects that hold only the helper index: the measured
// repositories are never written to.
type Sidecar struct {
	Journal *Journal
	// Scratch is the directory of the scratch projects.
	Scratch string

	// current is the arm whose sidecar runs; indexed is the pool each scratch project holds.
	current string
	indexed map[string]string
}

// Bind ranks the helpers of pool for a step.
func (s *Sidecar) Bind(ctx context.Context, a arm, pool *Pool, text string) (Answer, error) {
	return Once(s.Journal, strings.Join([]string{"bind", a.name, pool.id, text}, "|"), func() (Answer, error) {
		root, err := s.index(ctx, a, pool)
		if err != nil {
			return Answer{}, err
		}
		var out struct {
			Results      []bind.Binding `json:"results"`
			EmbedderUsed string         `json:"embedder_used"`
			RerankerUsed string         `json:"reranker_used"`
		}
		start := time.Now()
		params := map[string]any{"steps": []map[string]string{{"id": "s1", "text": text}}, "top_k": a.topK}
		if err := a.retriever().TestRAG(ctx, root, "test_rag.bind", params, &out); err != nil {
			return Answer{}, err
		}
		if len(out.Results) != 1 {
			return Answer{}, fmt.Errorf("test_rag.bind answered %d steps for 1", len(out.Results))
		}
		if a.rerank != "none" && out.RerankerUsed == "none" {
			return Answer{}, fmt.Errorf("%w: the sidecar has no reranker", ErrUnavailable)
		}
		b := out.Results[0]
		return Answer{Hits: hitsOf(b.Candidates), Confidence: b.Confidence, MatchedBy: b.MatchedBy, Embedder: out.EmbedderUsed,
			Reranker: out.RerankerUsed, MS: float64(time.Since(start).Microseconds()) / 1000}, nil
	})
}

// index writes the pool into the arm's scratch project once per run and returns the project's directory. Only one
// arm's sidecar is kept running, so two sets of models never share the memory.
func (s *Sidecar) index(ctx context.Context, a arm, pool *Pool) (string, error) {
	if s.current != a.name {
		rag.CloseSidecars()
		s.current, s.indexed = a.name, map[string]string{}
	}
	root := filepath.Join(s.Scratch, a.name, pool.Repo)
	if s.indexed[pool.Repo] == pool.id {
		return root, nil
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	var out struct {
		EmbedderUsed string `json:"embedder_used"`
	}
	if err := a.retriever().TestRAG(ctx, root, "test_rag.index", map[string]any{"chunks": pool.chunks}, &out); err != nil {
		return "", err
	}
	if a.embed != "none" && out.EmbedderUsed == "none" {
		return "", fmt.Errorf("%w: the sidecar has no embedder", ErrUnavailable)
	}
	s.indexed[pool.Repo] = pool.id
	return root, nil
}

// retriever runs the sidecar with exactly the arm's models. HF_HUB_OFFLINE keeps a run from downloading any.
func (a arm) retriever() *rag.Retriever {
	r := rag.NewRetriever()
	r.Env = []string{"DENDRITE_RAG_EMBED_BACKEND=" + a.embed, "DENDRITE_RAG_RERANK_BACKEND=" + a.rerank, "HF_HUB_OFFLINE=1"}
	return r
}

// hitsOf keeps the signature of the candidates a reranker may read, and only the name of the others.
func hitsOf(candidates []bind.Candidate) []Hit {
	hits := make([]Hit, 0, len(candidates))
	for i, c := range candidates {
		h := Hit{Symbol: c.Symbol, File: c.File, Score: c.Score}
		if i < recallK {
			h.Signature = c.Signature
		}
		hits = append(hits, h)
	}
	return hits
}

// denseOnly recovers the ranking of the vectors alone. The sidecar has no dense-only mode, but reciprocal rank
// fusion adds the two rankings' scores, so taking the BM25 score off the hybrid one leaves the dense part.
func denseOnly(hybrid, bm25 Answer) Answer {
	if hybrid.direct() {
		return hybrid
	}
	lexical := map[string]float64{}
	for _, h := range bm25.Hits {
		lexical[h.File+"\x00"+h.Symbol] = h.Score
	}
	dense := hybrid
	dense.Hits = append([]Hit(nil), hybrid.Hits...)
	for i, h := range dense.Hits {
		dense.Hits[i].Score = h.Score - lexical[h.File+"\x00"+h.Symbol]
	}
	sort.SliceStable(dense.Hits, func(i, j int) bool { return dense.Hits[i].Score > dense.Hits[j].Score })
	return dense
}
