package bind

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Cache keeps bindings on disk, one file per project, keyed by the normalized step. Reindexing the project's
// test namespaces invalidates it (Invalidate), so a cached REUSE never points at a helper that moved. A nil
// Cache caches nothing.
type Cache struct {
	// Dir holds the cache files.
	Dir string

	mu sync.Mutex
}

// Get returns the cached binding of step in the project at root.
func (c *Cache) Get(root, step string) (Binding, bool) {
	if c == nil {
		return Binding{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.load(root)[normalizedKey(step)]
	return b, ok
}

// Put remembers the binding of step.
func (c *Cache) Put(root, step string, b Binding) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	all := c.load(root)
	all[normalizedKey(step)] = b
	data, _ := json.Marshal(all)
	if os.MkdirAll(c.Dir, 0o755) == nil {
		_ = os.WriteFile(c.file(root), data, 0o644)
	}
}

// Invalidate forgets every binding of the project at root; `dendrite test index` calls it.
func (c *Cache) Invalidate(root string) error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.Remove(c.file(root)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (c *Cache) load(root string) map[string]Binding {
	all := map[string]Binding{}
	if data, err := os.ReadFile(c.file(root)); err == nil {
		_ = json.Unmarshal(data, &all)
	}
	return all
}

func (c *Cache) file(root string) string {
	abs, _ := filepath.Abs(root) // one file per project, however its root is spelled
	sum := sha256.Sum256([]byte(abs))
	return filepath.Join(c.Dir, hex.EncodeToString(sum[:8])+".json")
}

// normalizedKey is the step as the sidecar normalizes it: lowercase, single spaces, no leading Gherkin keyword
// and no trailing punctuation.
func normalizedKey(step string) string {
	words := strings.Fields(strings.ToLower(strings.TrimRight(step, ".!?:;")))
	if len(words) > 0 && strings.Contains(" given when then and but ", " "+words[0]+" ") {
		words = words[1:]
	}
	return strings.Join(words, " ")
}
