package dag

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"Dendrite/pkg/testkit"
)

// malformedPool writes a pool config that a hand edit broke, and returns its path and content.
func malformedPool(t *testing.T) (file, content string) {
	t.Helper()
	content = `{"version":"1.0.0","projects":[{"name":"kept","path":"/kept"},]}`
	file = filepath.Join(t.TempDir(), "pool.json")
	testkit.WriteFile(t, file, content, 0o644)
	return file, content
}

func contentOf(t *testing.T, file string) string {
	t.Helper()
	return string(testkit.Build(t, func() ([]byte, error) { return os.ReadFile(file) }))
}

func TestAMalformedPoolIsNeverOverwritten(t *testing.T) {
	member := testkit.Tree(t, map[string]string{"go.mod": "module example.com/new\n"})
	changes := map[string]func(pm *PoolManager) error{
		"add":    func(pm *PoolManager) error { _, err := pm.Add(member); return err },
		"remove": func(pm *PoolManager) error { return pm.Remove("kept") },
		"save":   func(pm *PoolManager) error { return pm.Save() },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			file, content := malformedPool(t)
			err := change(NewPoolManager(file))
			if !errors.Is(err, ErrManifestMalformed) {
				t.Fatalf("error = %v, want ErrManifestMalformed", err)
			}
			testkit.Contains(t, err.Error(), file, "invalid character")
			testkit.Equal(t, "content", contentOf(t, file), content)
		})
	}
}

func TestARepairedPoolCanBeChangedAfterLoad(t *testing.T) {
	file, _ := malformedPool(t)
	pm := NewPoolManager(file)
	testkit.WriteFile(t, file, `{"version":"1.0.0","projects":[{"name":"kept","path":"/kept"}]}`, 0o644)
	testkit.Check(t, pm.Load())
	testkit.Check(t, pm.Save())
	testkit.Contains(t, contentOf(t, file), `"kept"`)
}

func TestOpenPool(t *testing.T) {
	file, _ := malformedPool(t)
	if _, err := OpenPool(file); !errors.Is(err, ErrManifestMalformed) {
		t.Errorf("malformed: %v", err)
	}
	pm, err := OpenPool(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || len(pm.List()) != 0 {
		t.Errorf("a pool that does not exist yet must open empty: %v", err)
	}
}
