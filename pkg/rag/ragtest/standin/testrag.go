package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// testModels names the models a run is configured with, the way the sidecar reads them from its environment:
// "none" unless the backend is candle. STANDIN_NO_MODELS plays a machine whose models cannot be loaded, or, when it is
// "rerank", one that lacks only the reranker.
func testModels() (embedder, reranker string) {
	embedder, reranker = "none", "none"
	missing := os.Getenv("STANDIN_NO_MODELS")
	if os.Getenv("DENDRITE_RAG_EMBED_BACKEND") == "candle" && (missing == "" || missing == "rerank") {
		embedder = "candle:standin"
	}
	if os.Getenv("DENDRITE_RAG_RERANK_BACKEND") == "candle" && missing == "" {
		reranker = "cross-encoder"
	}
	return embedder, reranker
}

func testIndex(_ request, p params, resp map[string]interface{}) {
	embedder, _ := testModels()
	counts := map[string]int{}
	for _, raw := range p.Chunks {
		c := struct{ Namespace string }{"test_helpers"}
		_ = json.Unmarshal(raw, &c)
		counts[c.Namespace]++
	}
	resp["result"] = map[string]interface{}{"namespaces": counts, "embedder_used": embedder}
}

// testBind answers every step but "no answer".
func testBind(_ request, p params, resp map[string]interface{}) {
	var results []interface{}
	for _, st := range p.Steps {
		if st.Text == "no answer" {
			continue
		}
		results = append(results, bindStep(st.ID, st.Text, p.Thresholds.Reuse))
	}
	embedder, reranker := testModels()
	resp["result"] = map[string]interface{}{"results": results, "embedder_used": embedder, "reranker_used": reranker,
		"degraded": os.Getenv("STANDIN_DEGRADED") != ""}
}

// bindStep binds a step that mentions logging in to the stand-in's one helper, with a confidence of 0.9, and
// leaves every other step without candidates.
func bindStep(id, text string, reuse float64) map[string]interface{} {
	b := map[string]interface{}{"step_id": id, "normalized_hash": fmt.Sprintf("%032x", len(text)), "candidates": []interface{}{},
		"decision": "CREATE_NEW", "confidence": 0.0, "matched_by": "none"}
	if strings.Contains(strings.ToLower(text), "log") {
		b["candidates"] = []map[string]interface{}{{"symbol": "loginAs", "kind": "helper", "signature": "export async function loginAs(page: Page, user: User)",
			"import_path": "e2e/helpers/auth", "file": "e2e/helpers/auth.ts", "line_start": 4, "namespace": "test_helpers", "score": 0.9}}
		b["confidence"], b["matched_by"] = 0.9, "reranked"
		if 0.9 >= reuse {
			b["decision"] = "REUSE"
		}
	}
	return b
}
