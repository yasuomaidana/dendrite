package index

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Dendrite/pkg/coreclient"
	"Dendrite/pkg/coreclient/coretest"
	"Dendrite/pkg/rag/ragtest"
	"Dendrite/pkg/sidecar"
	"Dendrite/pkg/testintel/bind"
	"Dendrite/pkg/testkit"
)

const helperSource = "package a\nfunc newRig() int { return 1 }\nfunc TestA(t *testing.T) {}\n"

// rig is an indexer on stand-in sidecars and the file that records the calls of the rag one.
func rig(t *testing.T) (ix Indexer, log string) {
	t.Helper()
	coretest.UseStandin(t)
	ragtest.UseStandin(t, "1.17.0")
	log = filepath.Join(t.TempDir(), "calls")
	t.Setenv("STANDIN_LOG", log)
	core := coreclient.New(sidecar.DefaultLocator())
	t.Cleanup(func() { _ = core.Close() })
	return Indexer{Core: core, Cache: &bind.Cache{Dir: t.TempDir()}}, log
}

func repoWith(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for file, source := range files {
		testkit.WriteFile(t, filepath.Join(root, file), source, 0o644)
	}
	return root
}

// TestExtract reads the asked languages only, skips build output and counts the files the extractor refuses.
func TestExtract(t *testing.T) {
	ix, _ := rig(t)
	root := repoWith(t, map[string]string{"b/a_test.go": helperSource, "target/x_test.go": helperSource, "broken.go": "SYNTAX_ERROR",
		"c.py": helperSource, "types.d.ts": helperSource})
	got, err := Extract(context.Background(), ix.Core, root, []string{"go", "ts"})
	testkit.Check(t, err)
	testkit.Equal(t, "chunks", len(got.Chunks), 2)
	testkit.Equal(t, "file", got.Chunks[0].File, "b/a_test.go")
	testkit.Equal(t, "files", got.Files, 2)
	testkit.Equal(t, "refused", got.Refused, 1)
}

func TestExtractErrors(t *testing.T) {
	ix, _ := rig(t)
	ctx := context.Background()
	if _, err := Extract(ctx, ix.Core, filepath.Join(t.TempDir(), "gone"), Langs); err == nil {
		t.Error("a missing checkout must fail")
	}
	if _, err := fileChunks(ctx, ix.Core, "go", filepath.Join(t.TempDir(), "gone.go"), "gone.go"); err == nil {
		t.Error("a file that cannot be read must fail")
	}
	missing := coreclient.New(sidecar.Locator{})
	defer missing.Close()
	t.Setenv(sidecar.EnvVar(coreclient.BinaryName), "")
	t.Setenv("PATH", t.TempDir())
	if _, err := Extract(ctx, missing, repoWith(t, map[string]string{"a.go": helperSource}), Langs); err == nil {
		t.Error("a missing extractor must fail")
	}
}

// TestIndexStoresTheChunksAndForgetsOldBindings indexes a repository whose cached binding would go stale.
func TestIndexStoresTheChunksAndForgetsOldBindings(t *testing.T) {
	ix, _ := rig(t)
	root := repoWith(t, map[string]string{"a_test.go": helperSource})
	ix.Cache.Put(root, "log in", bind.Binding{Decision: bind.Reuse})
	got := ix.Index(context.Background(), Repo{Name: "app", Root: root})
	testkit.Equal(t, "error", got.Error, "")
	testkit.Equal(t, "helpers", got.Namespaces[Helpers], 1)
	testkit.Equal(t, "specs", got.Namespaces[Specs], 1)
	testkit.Equal(t, "files", got.Files, 1)
	if _, cached := ix.Cache.Get(root, "log in"); cached {
		t.Error("a binding of the old index must be forgotten")
	}
}

func TestIndexSaysWhatWentWrong(t *testing.T) {
	ix, log := rig(t)
	ctx := context.Background()
	root := repoWith(t, map[string]string{"a_test.go": helperSource})
	empty := ix.Index(ctx, Repo{Name: "docs", Root: t.TempDir()})
	testkit.Equal(t, "a repository without tests is no error", empty.Error, "")
	if _, err := os.Stat(log); err == nil {
		t.Error("nothing to store must not call the sidecar")
	}
	testkit.Contains(t, ix.Index(ctx, Repo{Root: filepath.Join(root, "gone")}).Error, "gone")

	inTheWay := ix
	inTheWay.Cache = &bind.Cache{Dir: t.TempDir()}
	inTheWay.Cache.Put(root, "log in", bind.Binding{})
	entries, err := os.ReadDir(inTheWay.Cache.Dir)
	testkit.Check(t, err)
	file := filepath.Join(inTheWay.Cache.Dir, entries[0].Name())
	testkit.Check(t, os.Remove(file))
	testkit.WriteFile(t, filepath.Join(file, "x"), "", 0o644) // a directory that os.Remove refuses
	if inTheWay.Index(ctx, Repo{Root: root}).Error == "" {
		t.Error("a cache that cannot be cleared must be reported")
	}

	t.Setenv("STANDIN_FAIL", "test_rag.index")
	testkit.Contains(t, ix.Index(ctx, Repo{Root: root}).Error, "test_rag.index")
}

// TestSearch asks one namespace and answers its helpers as search hits with absolute paths.
func TestSearch(t *testing.T) {
	_, log := rig(t)
	root := t.TempDir()
	hits, err := Search(context.Background(), root, "login", 3, Helpers)
	testkit.Check(t, err)
	testkit.Equal(t, "hits", len(hits), 1)
	testkit.Equal(t, "path", hits[0].FilePath, filepath.Join(root, "e2e/helpers/auth.ts"))
	testkit.Equal(t, "line", hits[0].LineStart, 4)
	testkit.Contains(t, hits[0].Heading, "loginAs")
	calls, err := os.ReadFile(log)
	testkit.Check(t, err)
	testkit.Contains(t, string(calls), `"namespaces":["test_helpers"]`, `"top_k":3`)

	none, err := Search(context.Background(), root, "no answer", 3, Helpers)
	testkit.Check(t, err)
	testkit.Equal(t, "no hits", len(none), 0)
	t.Setenv("STANDIN_FAIL", "test_rag.bind")
	if _, err := Search(context.Background(), root, "login", 3, Helpers); err == nil {
		t.Error("a failed search must be an error")
	}
}

func TestIsNamespace(t *testing.T) {
	for corpus, want := range map[string]bool{Helpers: true, Specs: true, Fixtures: true, "code": false, "": false} {
		testkit.Equal(t, corpus, IsNamespace(corpus), want)
	}
	testkit.Contains(t, strings.Join(Namespaces, " "), Helpers)
}
