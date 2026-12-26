package main

import (
	"cmp"
	"os"
	"strings"
)

// scripted are the methods that always answer the same.
var scripted = map[string]string{
	"embedders":           `{"backends":[{"name":"bge-small-en-v1.5","kind":"candle-metal","dimension":384,"loaded":true}],"active":"bge-small-en-v1.5"}`,
	"purge":               `{"purged":true,"chunks_removed":14}`,
	"symbols.definitions": `{"symbols":[{"name":"LocateBinary","path":"pkg/demo/demo.go","line":4,"kind":"function"}]}`,
	"symbols.references":  `{"references":[{"name":"LocateBinary","path":"pkg/rag/retriever.go","line":45,"kind":"call"}]}`,
	"symbols.hashes":      `{"hashes":[{"path":"pkg/demo/demo.go","symbol":"LocateBinary","kind":"function","hash":"c9ea3db2","start_line":4,"end_line":6}]}`,
	"grep":                `{"matches":[{"path":"pkg/demo/demo.go","line":4,"content":"func LocateBinary() {"}]}`,
	"history.search":      `{"hits":[{"commit":"649d054","author":"dev","date":"2026-10-25","message":"feat: RAG 1.9.0"}]}`,
	"sync":                `{"pushed":0,"pulled":0,"synchronized":true}`,
	"pull":                `{"pulled":0,"remote":"origin"}`,
	"push":                `{"pushed":0,"remote":"origin"}`,
	"graph.communities": `{"communities":[{"id":1,"label":"pkg/demo · LocateBinary","size":1,"files":["pkg/demo/demo.go"],` +
		`"top_symbols":[{"name":"LocateBinary","path":"pkg/demo/demo.go","line":4,"in_degree":25}],` +
		`"summary":"Community pkg/demo · LocateBinary: 1 files in pkg/demo (1)."}]}`,
	"graph.god_nodes": `{"nodes":[{"symbol":"LocateBinary","path":"pkg/demo/demo.go","line":4,"in_degree":25,"out_degree":0,"used_from_files":3,` +
		`"community":{"id":1,"label":"pkg/demo"},"summary":"Symbol LocateBinary in pkg/demo/demo.go:4 with 25 users."}]}`,
}

type object = map[string]interface{}

// computed are the methods whose answer depends on the environment or the call.
var computed = map[string]func(p params) any{
	"health": func(params) any {
		return object{"name": "dendrite-rag", "version": "0.1.0", "protocol": cmp.Or(os.Getenv("STANDIN_PROTOCOL"), "1.9.0"),
			"features": []string{"sqlite", "hnsw", "candle-metal"}}
	},
	"index": func(params) any {
		return object{"files_scanned": 1, "files_changed": 1, "embed_pending": 7, "embed_ms": 40, "embed_error": os.Getenv("STANDIN_EMBED_ERROR")}
	},
	"settings": func(params) any {
		return object{"settings": object{"ask": map[string]string{"local_model": os.Getenv("STANDIN_ASK_LOCAL_MODEL")}}}
	},
	"status":         func(params) any { return status() },
	"rank":           func(p params) any { return object{"ranked": rank(p)} },
	"chunks.get":     func(p params) any { return object{"hits": chunks(p)} },
	"search":         func(p params) any { return object{"hits": matches(p)} },
	"context":        func(p params) any { return contextPack(p) },
	"graph.path":     func(p params) any { return graphPath(cmp.Or(p.From, "Run"), cmp.Or(p.To, "LocateBinary")) },
	"graph.explain":  func(p params) any { return graphExplain(cmp.Or(p.Target, "LocateBinary")) },
	"test_rag.index": func(p params) any { return testIndex(p) },
	"test_rag.bind":  func(p params) any { return testBind(p) },
}

func status() object {
	out := object{"files": 1, "chunks": 14, "vectors": 7, "embed_coverage": 0.5}
	if w := os.Getenv("STANDIN_WARN"); w != "" {
		out["warnings"] = []string{w}
	}
	return out
}

func contextPack(p params) object {
	hits := matches(p)
	tokens := 0
	for i := range hits {
		if p.Detail == "map" {
			hits[i].Content, _, _ = strings.Cut(hits[i].Content, "\n")
			hits[i].Outline = true
		}
		tokens += len(hits[i].Content) / 4
	}
	return object{"spans": hits, "tokens": tokens, "abstained": os.Getenv("STANDIN_ABSTAIN") == "1", "embed_tokens": 12, "budget_tokens_remaining": 8000}
}

func graphPath(from, to string) object {
	return object{"found": true, "directed": true, "level": "symbol", "steps": []object{
		{"node": from, "location": "pkg/demo/from.go:1"},
		{"node": to, "location": "pkg/demo/to.go:10", "via": "call"},
	}}
}

func graphExplain(target string) object {
	return object{"matches": []object{{
		"kind": "symbol", "symbol": target, "community": object{"id": 1, "label": "pkg/demo"},
		"sites":    []object{{"path": "pkg/demo/demo.go", "line": 4, "chunk": "pkg/demo/demo.go#1"}},
		"god_node": true, "in_degree": 25, "out_degree": 0,
		"users":   []object{{"symbol": "Run", "path": "pkg/rag/retriever.go", "line": 45, "kind": "call"}},
		"uses":    []object{},
		"summary": "Symbol " + target + " in pkg/demo/demo.go:4.",
	}}}
}
