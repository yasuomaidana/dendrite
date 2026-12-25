package opstools_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"Dendrite/pkg/mcpserver/mcptest"
	"Dendrite/pkg/mcpserver/opstools"
	"Dendrite/pkg/store/segmented"
	"Dendrite/pkg/testkit"
)

// storeToolNames are the tools that need the analysis store.
var storeToolNames = []string{
	"dendrite_store_status", "dendrite_store_commit_chunk", "dendrite_store_query_partial", "dendrite_store_inspect", "dendrite_store_rm",
}

// useStore points the store tools at the store in dir, which it opens for the test to work on.
func useStore(t *testing.T, dir string) *segmented.SegmentedStore {
	t.Helper()
	old := opstools.DefaultMCPStore
	opstools.DefaultMCPStore = opstools.NewStoreSource(dir)
	t.Cleanup(func() { opstools.DefaultMCPStore = old })
	return testkit.Build(t, func() (*segmented.SegmentedStore, error) { return opstools.DefaultMCPStore.Store(context.Background()) })
}

// unopenableStore points the store tools at a directory that cannot be created, because its parent is a file, and
// returns that file.
func unopenableStore(t *testing.T) string {
	t.Helper()
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old := opstools.DefaultMCPStore
	opstools.DefaultMCPStore = opstools.NewStoreSource(filepath.Join(blocker, "store"))
	t.Cleanup(func() { opstools.DefaultMCPStore = old })
	return blocker
}

func TestStoreToolsAreListedAndGiveTheReasonWhenTheStoreCannotBeOpened(t *testing.T) {
	blocker := unopenableStore(t)
	srv := mcptest.ToolsWith(t, nil, "")
	for _, name := range storeToolNames {
		text, isErr := mcptest.CallTool(t, srv, name, `{"project":"p","chunk_id":"c","identifier":"i","data":"d","store_id":"p","force":true}`)
		if !isErr || !strings.Contains(text, "Cannot open the analysis store") || !strings.Contains(text, "not a directory") {
			t.Errorf("%s = %q (error %v), want the reason the store cannot be opened", name, text, isErr)
		}
	}

	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	if text, isErr := mcptest.CallTool(t, srv, "dendrite_store_status", `{}`); isErr {
		t.Errorf("the next call did not try again: %s", text)
	}
}

func TestAStoreSourceReadsAndUpdatesCheckpoints(t *testing.T) {
	st := useStore(t, t.TempDir())
	ctx := context.Background()
	seg := segmented.Segment{Hash: st.ComputeHash([]byte("d")), Type: segmented.SegmentFile, Identifier: "i", Project: "p"}
	if _, err := st.CommitChunk(ctx, "p", "c", []segmented.Segment{seg}, map[string][]byte{seg.Hash: []byte("d")}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := opstools.DefaultMCPStore.UpdateCheckpointState(ctx, "c", segmented.StatePausedQuotaFloor); err != nil {
		t.Fatal(err)
	}
	cp, err := opstools.DefaultMCPStore.GetCheckpoint(ctx, "c")
	if err != nil || cp.State != segmented.StatePausedQuotaFloor {
		t.Fatalf("checkpoint = %+v, %v", cp, err)
	}
}

func TestAStoreSourceReportsAStoreItCannotOpen(t *testing.T) {
	unopenableStore(t)
	ctx := context.Background()
	if _, err := opstools.DefaultMCPStore.GetCheckpoint(ctx, "c"); err == nil {
		t.Error("GetCheckpoint: no error")
	}
	if _, err := opstools.DefaultMCPStore.UpdateCheckpointState(ctx, "c", segmented.StateStored); err == nil {
		t.Error("UpdateCheckpointState: no error")
	}
}

func TestALockedStoreDelaysItsCallersOnlyOnce(t *testing.T) {
	dir := t.TempDir()
	release := testkit.LockSQLite(t, filepath.Join(dir, "meta.db"))
	defer release()
	src := opstools.NewStoreSource(dir)

	const callers = 4
	errs := make(chan error, callers)
	start := time.Now()
	for range callers {
		go func() {
			_, err := src.Store(context.Background())
			errs <- err
		}()
	}

	// A caller with less time than the open takes leaves at its own deadline, although the others still wait.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := src.Store(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("the caller with a deadline got %v", err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the caller with a deadline of 100ms waited %s", took)
	}

	for range callers {
		if err := <-errs; err == nil || !strings.Contains(err.Error(), "another process keeps the store locked") {
			t.Errorf("error = %v, want one that names the lock", err)
		}
	}
	if took := time.Since(start); took > 10*time.Second { // one open gives up after 5 s
		t.Errorf("%d callers waited %s: each repeated the open", callers, took)
	}

	release()
	if _, err := src.Store(context.Background()); err != nil {
		t.Errorf("after the lock was released: %v", err)
	}
}

func TestAnOpenStoreIsReturnedEvenWhenTheCallerIsOutOfTime(t *testing.T) {
	st := useStore(t, t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range 50 { // a random choice between both would fail here
		if got, err := opstools.DefaultMCPStore.Store(ctx); err != nil || got != st {
			t.Fatalf("Store = %p, %v; want %p", got, err, st)
		}
	}
}

// childEnv marks a process that runChild starts.
const childEnv = "OPSTOOLS_TEST_CHILD"

// TestMain installs the shared sidecars, except in a child process, whose tests use none: building them there would
// keep the processes from starting together.
func TestMain(m *testing.M) {
	if os.Getenv(childEnv) != "" {
		os.Exit(m.Run())
	}
	mcptest.Main(m)
}

// runChild runs one test of this binary in a new process whose home and state directories are home and state.
func runChild(t *testing.T, home, state, test string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+test+"$", "-test.count=1")
	cmd.Env = append(os.Environ(), "HOME="+home, "DENDRITE_STATE_DIR="+state, childEnv+"=1")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// TestStoreToolsInOneProcess is also the body of the processes that
// TestSeveralProcessesStartAtOnceWithoutLosingStoreTools starts.
func TestStoreToolsInOneProcess(t *testing.T) {
	srv := mcptest.ToolsWith(t, nil, "")
	for _, name := range storeToolNames {
		if _, ok := srv.Handler(name); !ok {
			t.Errorf("%s is not listed", name)
		}
	}
	if text, isErr := mcptest.CallTool(t, srv, "dendrite_store_status", `{}`); isErr {
		t.Errorf("dendrite_store_status: %s", text)
	}
}

func TestSeveralProcessesStartAtOnceWithoutLosingStoreTools(t *testing.T) {
	const processes, rounds = 6, 3
	for range rounds {
		home, state := t.TempDir(), t.TempDir()
		var wg sync.WaitGroup
		for range processes {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if out, err := runChild(t, home, state, "TestStoreToolsInOneProcess"); err != nil {
					t.Errorf("%v\n%s", err, out)
				}
			}()
		}
		wg.Wait()
	}
}

// TestImportingThePackageOpensNoFile starts a process that imports the package and runs no test. The configuration
// files are named pipes without a writer, so a process that opens one at import never ends.
func TestImportingThePackageOpensNoFile(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	for _, name := range []string{"scheduler_policy.json", "governor_config.json"} {
		if out, err := exec.Command("mkfifo", filepath.Join(state, name)).CombinedOutput(); err != nil {
			t.Fatalf("mkfifo: %v\n%s", err, out)
		}
	}
	if out, err := runChild(t, home, state, "NoSuchTest"); err != nil {
		t.Fatalf("the process did not end: %v\n%s", err, out)
	}
	for _, dir := range []string{filepath.Join(home, ".dendrite"), filepath.Join(state, "store")} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("importing the package created %s", dir)
		}
	}
}
