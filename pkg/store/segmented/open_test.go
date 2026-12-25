package segmented

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"Dendrite/pkg/statedir"
	"Dendrite/pkg/testkit"
)

func TestOneNewStoreOpensFromSeveralProcessesAtOnce(t *testing.T) {
	const openers, rounds = 6, 10 // every open is a sqlite3 process of its own
	for range rounds {
		dir := t.TempDir()
		var wg sync.WaitGroup
		for range openers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := NewSegmentedStore(dir); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
	}
}

func TestRetryLockedRepeatsOnlyForALock(t *testing.T) {
	locked, other := errors.New("sqlite error: database is locked (5)"), errors.New("no such file")
	for name, c := range map[string]struct {
		results []error
		calls   int
		want    error
	}{
		"success":            {[]error{nil}, 1, nil},
		"lock then success":  {[]error{locked, locked, nil}, 3, nil},
		"another error":      {[]error{other, nil}, 1, other},
		"lock then an error": {[]error{locked, other, nil}, 2, other},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			err := retryLocked(time.Minute, 0, func(time.Duration) error { calls++; return c.results[calls-1] })
			if calls != c.calls || !errors.Is(err, c.want) {
				t.Errorf("%d calls, %v; want %d calls, %v", calls, err, c.calls, c.want)
			}
		})
	}
}

func TestRetryLockedGivesUpAtTheLimit(t *testing.T) {
	const limit = 60 * time.Millisecond
	locked := errors.New("database is locked")
	var waits []time.Duration
	err := retryLocked(limit, 20*time.Millisecond, func(wait time.Duration) error {
		waits = append(waits, wait)
		return locked
	})
	if !errors.Is(err, locked) || !strings.Contains(err.Error(), "another process keeps the store locked") {
		t.Errorf("error = %v", err)
	}
	if len(waits) == 0 || len(waits) > 4 {
		t.Errorf("%d attempts in %s with pauses of 20ms", len(waits), limit)
	}
	for i, w := range waits {
		if w <= 0 || w > limit || (i > 0 && w >= waits[i-1]) {
			t.Errorf("attempt %d may wait %s: want only what is left of %s", i, w, limit)
		}
	}
}

func TestAStoreThatStaysLockedFailsWithinTheLimit(t *testing.T) {
	dir := t.TempDir()
	defer testkit.LockSQLite(t, filepath.Join(dir, "meta.db"))()
	start := time.Now()
	_, err := NewSegmentedStore(dir)
	if err == nil || !strings.Contains(err.Error(), "another process keeps the store locked") {
		t.Errorf("error = %v, want one that names the lock", err)
	}
	if took := time.Since(start); took > 2*lockWait {
		t.Errorf("the open took %s, limit %s", took, lockWait)
	}
}

func TestTheDefaultDirectoryIsTheHomeStoreExceptInTests(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got, want := defaultBaseDir(), statedir.Resolve(".dendrite/store"); got != want {
		t.Errorf("in a test binary: %q, want %q", got, want)
	}

	isTestBinary = func() bool { return false }
	t.Cleanup(func() { isTestBinary = testing.Testing })
	if got, want := defaultBaseDir(), filepath.Join(home, ".dendrite", "store"); got != want {
		t.Errorf("in the program: %q, want %q", got, want)
	}
}
