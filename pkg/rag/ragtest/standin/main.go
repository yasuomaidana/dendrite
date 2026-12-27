// Command standin speaks the dendrite-rag sidecar protocol for Dendrite's tests, which
// must not depend on a Rust build. It does no ranking of its own: search and context
// return the project's text files that contain a query word, one whole-file span each,
// most matching words first, then by path; context with detail "map" returns each file's
// first line as its outline. rank orders the supplied documents by the number of query
// words they contain, then by id, with RRF scores 1/(60+rank) and no dense scores. index reports files_changed 1 and embed_pending 7, status an
// embed_coverage of 0.5. ask answers from those matches without a model: STANDIN_LOCAL=fail
// makes the local tier fail, so escalation is needed unless paid use is allowed.
// STANDIN_LOG names a file that records each call's method and params;
// STANDIN_FAIL=<method> makes that method return an engine error; STANDIN_PAID=fail makes the
// paid tier fail; STANDIN_PROTOCOL sets
// the protocol version the handshake reports (default 1.7.0); STANDIN_ASK_LOCAL_MODEL the
// project's [ask] local_model that settings reports.
package main

import (
	"bufio"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type request struct {
	ID     int64           `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type params struct {
	Root        string   `json:"root"`
	Query       string   `json:"query"`
	TopK        int      `json:"top_k"`
	Paths       []string `json:"paths"`
	Limit       int      `json:"limit"`
	MinSize     int      `json:"min_size"`
	MinInDegree int      `json:"min_in_degree"`
	From        string   `json:"from"`
	To          string   `json:"to"`
	Kinds       []string `json:"kinds"`
	MaxHops     int      `json:"max_hops"`
	Target      string   `json:"target"`
	Question    string   `json:"question"`
	Mode        string   `json:"mode"`
	AllowPaid   bool     `json:"allow_paid"`
	LocalModel  string   `json:"local_model"`
	PaidModel   string   `json:"paid_model"`
	Detail      string   `json:"detail"`
	IDs         []string `json:"ids"`
	Documents   []struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	} `json:"documents"`
	Steps []struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	} `json:"steps"`
	Thresholds struct {
		Reuse float64 `json:"reuse"`
	} `json:"thresholds"`
	Chunks []json.RawMessage `json:"chunks"`
}

type hit struct {
	ChunkID   string   `json:"chunk_id"`
	Path      string   `json:"path"`
	StartLine int      `json:"start_line"`
	EndLine   int      `json:"end_line"`
	Scope     []string `json:"scope"`
	Score     float64  `json:"score"`
	Content   string   `json:"content"`
	Outline   bool     `json:"outline,omitempty"`
}

func main() {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<24)
	out := json.NewEncoder(os.Stdout)
	for in.Scan() {
		var req request
		if err := json.Unmarshal(in.Bytes(), &req); err != nil {
			continue
		}
		record(req)
		resp := map[string]interface{}{"jsonrpc": "2.0", "id": req.ID}
		if result, failure := answer(req); failure != nil {
			resp["error"] = failure
		} else {
			resp["result"] = result
		}
		_ = out.Encode(resp)
	}
}

// record appends the call to the file STANDIN_LOG names.
func record(req request) {
	log := os.Getenv("STANDIN_LOG")
	if log == "" || req.Method == "health" {
		return
	}
	if f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		_, _ = f.WriteString(req.Method + " " + string(req.Params) + "\n")
		_ = f.Close()
	}
}

// answer is the result of a call, or the JSON-RPC error that replaces it.
func answer(req request) (result any, failure map[string]interface{}) {
	if req.Method != "health" && req.Method == os.Getenv("STANDIN_FAIL") {
		return nil, engineError("boom", "index")
	}
	var p params
	_ = json.Unmarshal(req.Params, &p)
	if text, ok := scripted[req.Method]; ok {
		return json.RawMessage(text), nil
	}
	if compute, ok := computed[req.Method]; ok {
		return compute(p), nil
	}
	if strings.HasPrefix(req.Method, "quality.") {
		return quality(req.Method, p.Root, req.Params), nil
	}
	if req.Method == "ask" {
		r, message := ask(p)
		if message != "" {
			return nil, engineError(message, "llm")
		}
		return r, nil
	}
	return nil, map[string]interface{}{"code": -32601, "message": "method not found"}
}

func engineError(message, kind string) map[string]interface{} {
	return map[string]interface{}{"code": -32000, "message": message, "data": map[string]string{"kind": kind}}
}

func rank(p params) []map[string]interface{} {
	words := strings.Fields(strings.ToLower(p.Query))
	type doc struct {
		id      string
		lexical int
	}
	docs := make([]doc, 0, len(p.Documents))
	for _, d := range p.Documents {
		text := strings.ToLower(d.Text)
		n := 0
		for _, w := range words {
			if strings.Contains(text, w) {
				n++
			}
		}
		docs = append(docs, doc{d.ID, n})
	}
	sort.SliceStable(docs, func(i, j int) bool {
		if docs[i].lexical != docs[j].lexical {
			return docs[i].lexical > docs[j].lexical
		}
		return docs[i].id < docs[j].id
	})
	if p.TopK > 0 && len(docs) > p.TopK {
		docs = docs[:p.TopK]
	}
	ranked := make([]map[string]interface{}, 0, len(docs))
	for i, d := range docs {
		ranked = append(ranked, map[string]interface{}{"id": d.id, "score": 1 / float64(60+i+1), "lexical": float64(d.lexical)})
	}
	return ranked
}

func matches(p params) []hit {
	words := strings.Fields(strings.ToLower(p.Query))
	var hits []hit
	_ = filepath.WalkDir(p.Root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != p.Root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(p.Root, path)
		rel = filepath.ToSlash(rel)
		if len(p.Paths) > 0 && !contains(p.Paths, rel) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		text := strings.ToLower(string(data))
		n := 0
		for _, w := range words {
			if strings.Contains(text, strings.Trim(w, "?.,!`'\"")) {
				n++
			}
		}
		if n > 0 {
			hits = append(hits, hit{
				ChunkID: rel + "#1", Path: rel, StartLine: 1,
				EndLine: strings.Count(string(data), "\n") + 1,
				Score:   float64(n) / float64(len(words)), Content: string(data),
			})
		}
		return nil
	})
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Path < hits[j].Path
	})
	if p.TopK > 0 && len(hits) > p.TopK {
		hits = hits[:p.TopK]
	}
	return hits
}

// ask answers like dendrite-rag's ask method, without a model; the second result is the
// error a failed paid model gives (STANDIN_PAID=fail).
func ask(p params) (map[string]interface{}, string) {
	topK := p.TopK
	if topK <= 0 {
		topK = 4
	}
	hits := matches(params{Root: p.Root, Query: p.Question, TopK: topK})
	local := p.LocalModel
	if local == "" {
		local = "local-coder"
	}
	out := map[string]interface{}{
		"hits": hits, "prompt_tokens": 100, "output_tokens": 20,
		"timings": map[string]interface{}{"retrieval": map[string]int{"total_ms": 3}, "local_ms": 120, "paid_ms": 0, "total_ms": 123},
	}
	if abstain := os.Getenv("STANDIN_ABSTAIN"); abstain != "" {
		out["abstained"] = true
		if abstain == "1" { // "untiered" leaves the tier for the caller to name
			out["source_tier"] = "abstained"
		}
		out["answer"] = ""
		return out, ""
	}
	paidFails := os.Getenv("STANDIN_PAID") == "fail"
	const paidError = "paid model gemini: quota exceeded"
	paid := func(tier string) map[string]interface{} {
		out["source_tier"], out["model"], out["escalated"] = tier, p.PaidModel, true
		out["answer"] = "paid answer for: " + p.Question
		out["timings"].(map[string]interface{})["paid_ms"] = 250
		return out
	}
	localFails := os.Getenv("STANDIN_LOCAL") == "fail"
	localAnswer := func() map[string]interface{} {
		out["source_tier"], out["model"], out["escalated"] = "local-rag", local, false
		out["answer"] = "local answer for: " + p.Question
		return out
	}
	switch {
	case (p.Mode == "paid" || (localFails && p.AllowPaid)) && paidFails:
		return nil, paidError
	case p.Mode == "paid":
		return paid("paid-cloud"), ""
	case localFails && !p.AllowPaid:
		out["escalation_needed"], out["local_error"], out["model"], out["answer"] = true, "local model down", local, ""
		return out, ""
	case localFails:
		out["local_error"] = "local model down"
		return paid("paid-cloud"), ""
	case p.Mode == "hybrid" && paidFails:
		// The draft is still an answer when refinement fails.
		out["local_error"] = "paid refinement failed: " + paidError
		return localAnswer(), ""
	case p.Mode == "hybrid":
		out["local_draft"] = "local draft"
		r := paid("hybrid")
		r["model"] = local + " -> " + p.PaidModel
		return r, ""
	}
	return localAnswer(), ""
}

// chunks returns the whole files named by `<path>#1` ids.
func chunks(p params) []hit {
	var out []hit
	for _, id := range p.IDs {
		rel := strings.TrimSuffix(id, "#1")
		data, err := os.ReadFile(filepath.Join(p.Root, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		out = append(out, hit{ChunkID: id, Path: rel, StartLine: 1, EndLine: strings.Count(string(data), "\n") + 1, Content: string(data)})
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
