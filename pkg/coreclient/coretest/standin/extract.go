package main

import (
	"encoding/json"
	"path"
	"regexp"
	"strings"
)

// goFunc matches a one-line Go function declaration.
var goFunc = regexp.MustCompile(`^(func (\w+)\(.*?\)[^{]*?)\s*\{`)

// extractTests lists the Go functions of a file: a Test function is a spec, any other one a helper. A source that
// mentions SYNTAX_ERROR is refused.
func extractTests(params json.RawMessage, _ options) (any, map[string]interface{}) {
	var p struct{ Lang, Path, Source string }
	_ = json.Unmarshal(params, &p)
	if strings.Contains(p.Source, "SYNTAX_ERROR") {
		return nil, rpcError(-32602, "syntax error in source")
	}
	chunks := []map[string]any{}
	for i, line := range strings.Split(p.Source, "\n") {
		m := goFunc.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		kind, namespace := "helper", "test_helpers"
		if strings.HasPrefix(m[2], "Test") {
			kind, namespace = "spec", "test_specs"
		}
		chunks = append(chunks, map[string]any{"symbol": m[2], "kind": kind, "signature": m[1], "doc": "", "import_path": path.Dir(p.Path),
			"file": p.Path, "line_start": i + 1, "line_end": i + 1, "lang": p.Lang, "namespace": namespace})
	}
	return map[string]any{"chunks": chunks}, nil
}
