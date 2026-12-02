package rag

import (
	"context"
	"fmt"
	"strings"
)

// methodProtocolMinor is the first sidecar protocol minor (1.x) that serves each versioned pass-through method.
var methodProtocolMinor = map[string]int{
	"quality.loc": 10, "quality.clones": 11, "quality.rstest": 11, "quality.complexity": 12, "quality.structure": 12,
	"test_rag.index": 17, "test_rag.bind": 17,
}

// Quality runs one of the sidecar's quality gates (`quality.loc`, `quality.clones`, `quality.complexity`, `quality.structure`, `quality.rstest`) over the
// project at root and decodes its report into out. params carries the gate's limits; root is added. A missing or
// too old sidecar is an error that says how to install it, never a silent skip.
func (r *Retriever) Quality(ctx context.Context, root, method string, params map[string]interface{}, out interface{}) error {
	return r.versioned(ctx, "quality.", root, method, params, out)
}

// TestRAG runs `test_rag.index` or `test_rag.bind` (Test Intelligence, DRAG-134) on the project at root, the same way.
func (r *Retriever) TestRAG(ctx context.Context, root, method string, params map[string]interface{}, out interface{}) error {
	return r.versioned(ctx, "test_rag.", root, method, params, out)
}

// versioned runs a method of the family named by prefix once the sidecar speaks a protocol that has it.
func (r *Retriever) versioned(ctx context.Context, prefix, root, method string, params map[string]interface{}, out interface{}) error {
	minor, known := methodProtocolMinor[method]
	if !known || !strings.HasPrefix(method, prefix) {
		return fmt.Errorf("unknown %s method %q", strings.TrimSuffix(prefix, "."), method)
	}
	if root == "" {
		root = "."
	}
	dir, _, err := projectRoot(root)
	if err != nil {
		return err
	}
	c, err := r.dial(ctx)
	if err != nil {
		return err
	}
	if protocolMinor(c.Health.Protocol) < minor {
		return fmt.Errorf("%w: %s speaks protocol %s; %s needs 1.%d or later; %s",
			ErrSidecarTooOld, c.Path, c.Health.Protocol, method, minor, InstallHint)
	}
	call := map[string]interface{}{"root": dir}
	for k, v := range params {
		call[k] = v
	}
	if err := c.Call(ctx, method, call, out); err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	return nil
}
