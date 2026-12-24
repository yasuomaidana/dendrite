package eval

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"Dendrite/pkg/testkit"
)

// TestJournalResumes stops a run and starts it again: what was answered is not asked again, also after a torn write.
func TestJournalResumes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "journal.jsonl")
	calls := 0
	count := func() (int, error) { calls++; return calls, nil }

	j := testkit.Build(t, func() (*Journal, error) { return OpenJournal(path) })
	for range 2 {
		got, err := Once(j, "a", count)
		testkit.Check(t, err)
		testkit.Equal(t, "answer", got, 1)
	}
	testkit.Check(t, j.Close())
	f := testkit.Build(t, func() (*os.File, error) { return os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644) })
	_, err := f.WriteString(`{"key":"torn","val`)
	testkit.Check(t, err)
	testkit.Check(t, f.Close())

	j = testkit.Build(t, func() (*Journal, error) { return OpenJournal(path) })
	got, err := Once(j, "a", count)
	testkit.Check(t, err)
	testkit.Equal(t, "the answer of the first run", got, 1)
	got, err = Once(j, "torn", count)
	testkit.Check(t, err)
	testkit.Equal(t, "the torn entry is asked again", got, 2)
	testkit.Check(t, j.Close())

	j = testkit.Build(t, func() (*Journal, error) { return OpenJournal(path) })
	defer j.Close()
	got, err = Once(j, "torn", count)
	testkit.Check(t, err)
	testkit.Equal(t, "an entry written after a torn line is kept", got, 2)
}

func TestJournalErrors(t *testing.T) {
	file := testkit.RegularFile(t)
	if _, err := OpenJournal(filepath.Join(file, "x", "journal.jsonl")); err == nil {
		t.Error("a directory that cannot be made must fail")
	}
	if _, err := OpenJournal(t.TempDir()); err == nil {
		t.Error("a directory is not a journal")
	}
	j := testkit.Build(t, func() (*Journal, error) { return OpenJournal(filepath.Join(t.TempDir(), "j.jsonl")) })
	boom := errors.New("boom")
	if _, err := Once(j, "k", func() (int, error) { return 0, boom }); !errors.Is(err, boom) {
		t.Errorf("err = %v", err)
	}
	got, err := Once(j, "k", func() (int, error) { return 7, nil })
	testkit.Check(t, err)
	testkit.Equal(t, "a failure is not remembered", got, 7)
	testkit.Check(t, j.Close())
	if _, err := Once(j, "late", func() (int, error) { return 1, nil }); err == nil {
		t.Error("an answer that cannot be written must fail")
	}
}
