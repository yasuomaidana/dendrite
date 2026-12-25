package segmented

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"Dendrite/pkg/statedir"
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
		"lock that stays":    {[]error{locked, locked, locked, locked}, 3, locked},
		"another error":      {[]error{other, nil}, 1, other},
		"lock then an error": {[]error{locked, other, nil}, 2, other},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			err := retryLocked(3, 0, func() error { calls++; return c.results[calls-1] })
			if calls != c.calls || !errors.Is(err, c.want) {
				t.Errorf("%d calls, %v; want %d calls, %v", calls, err, c.calls, c.want)
			}
		})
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
