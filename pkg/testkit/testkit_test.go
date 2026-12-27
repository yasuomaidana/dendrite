package testkit

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteFileCreatesParentsAndAppliesTheMode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a", "b", "f.txt")
	WriteFile(t, p, "hello", 0o600)
	info, err := os.Stat(p)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("stat = %v, %v", info, err)
	}
	if got, _ := os.ReadFile(p); string(got) != "hello" {
		t.Errorf("content = %q", got)
	}
}

func TestRegularFileExists(t *testing.T) {
	if info, err := os.Stat(RegularFile(t)); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("stat = %v, %v", info, err)
	}
}

func TestTreeWritesEveryFile(t *testing.T) {
	files := map[string]string{"a.txt": "one", "b/c.txt": "two"}
	dir := Tree(t, files)
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(dir, name))
		Check(t, err)
		Equal(t, name, string(got), want)
	}
}

func TestFreePortIsUsable(t *testing.T) {
	if p := FreePort(t); p <= 0 || p > 65535 {
		t.Fatalf("port = %d", p)
	}
}

func TestGitInitNamesTheFirstBranch(t *testing.T) {
	dir := t.TempDir()
	GitInit(t, dir, "trunk")
	if got := Git(t, dir, "symbolic-ref", "--short", "HEAD"); got != "trunk" {
		t.Fatalf("branch = %q", got)
	}
}

func TestLockSQLiteLocksTheDatabaseUntilRelease(t *testing.T) {
	db := filepath.Join(t.TempDir(), "x.db")
	write := func() error { return exec.Command("sqlite3", db, "CREATE TABLE a(b);").Run() }
	release := LockSQLite(t, db)
	if write() == nil {
		t.Error("a write succeeded while the database was locked")
	}
	release()
	release() // a second call does nothing
	if err := write(); err != nil {
		t.Errorf("a write after the release: %v", err)
	}
}

func TestLockSQLiteStopsTheTestWhenItCannotLock(t *testing.T) {
	db := filepath.Join(t.TempDir(), "missing", "x.db")
	r := &recorder{}
	if msg := failsWith(r, func() { LockSQLite(r, db) }); !strings.Contains(msg, "did not lock") {
		t.Errorf("message = %q", msg)
	}
}

// recorder is a T whose Fatal stops the helper the way *testing.T does, and remembers the message.
type recorder struct {
	dir string
	msg string
}

type stopped struct{}

func (r *recorder) Helper()           {}
func (r *recorder) TempDir() string   { return r.dir }
func (r *recorder) Fatal(args ...any) { r.msg = fmt.Sprint(args...); panic(stopped{}) }
func (r *recorder) Fatalf(format string, args ...any) {
	r.msg = fmt.Sprintf(format, args...)
	panic(stopped{})
}

func (r *recorder) Errorf(format string, args ...any) { r.msg = fmt.Sprintf(format, args...) }

func TestEqualReportsOnlyAMismatch(t *testing.T) {
	r := &recorder{}
	Equal(r, "same", 3, 3)
	if r.msg != "" {
		t.Fatalf("equal values reported %q", r.msg)
	}
	Equal(r, "count", 3, 4)
	if r.msg != "count = 3, want 4" {
		t.Fatalf("mismatch reported %q", r.msg)
	}
}

// failsWith runs fn and returns what the helper reported before stopping ("" when it did not).
func failsWith(r *recorder, fn func()) (msg string) {
	defer func() {
		if p := recover(); p != nil {
			if _, ok := p.(stopped); !ok {
				panic(p)
			}
			msg = r.msg
		}
	}()
	fn()
	return ""
}

func TestHelpersStopTheTestWhenTheyCannotDoTheirJob(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &recorder{dir: t.TempDir()}
	if failsWith(r, func() { WriteFile(r, filepath.Join(file, "sub", "f"), "x", 0o644) }) == "" {
		t.Error("a parent that is a file cannot be created")
	}
	if failsWith(r, func() { WriteFile(r, t.TempDir(), "x", 0o644) }) == "" {
		t.Error("a path that is a directory cannot be written")
	}
	if failsWith(r, func() { Git(r, t.TempDir(), "no-such-subcommand") }) == "" {
		t.Error("a failing git command stops the test")
	}
}

func TestFreePortStopsTheTestWhenNothingCanListen(t *testing.T) {
	old := listen
	listen = func(string, string) (net.Listener, error) { return nil, errors.New("no network") }
	t.Cleanup(func() { listen = old })
	r := &recorder{dir: t.TempDir()}
	if failsWith(r, func() { FreePort(r) }) == "" {
		t.Error("expected the helper to stop the test")
	}
}

func TestCheckStopsTheTestOnlyOnAnError(t *testing.T) {
	Check(t, nil)
	r := &recorder{dir: t.TempDir()}
	if failsWith(r, func() { Check(r, errors.New("boom")) }) != "boom" {
		t.Error("Check must stop the test with the error")
	}
}

func TestBuildReturnsTheValueOrStopsTheTest(t *testing.T) {
	if got := Build(t, func() (int, error) { return 3, nil }); got != 3 {
		t.Fatalf("Build = %d", got)
	}
	r := &recorder{dir: t.TempDir()}
	if failsWith(r, func() { Build(r, func() (int, error) { return 0, errors.New("nope") }) }) != "nope" {
		t.Error("Build must stop the test with the error")
	}
}

func TestTableChecksEveryInput(t *testing.T) {
	r := &recorder{}
	Table(r, map[string]int{"a": 1, "bb": 2}, func(in string) int { return len(in) })
	if r.msg != "a = 1, want 1" && r.msg != "" {
		t.Fatalf("unexpected report %q", r.msg)
	}
	Table(r, map[string]int{"ccc": 1}, func(in string) int { return len(in) })
	if r.msg != "ccc = 3, want 1" {
		t.Fatalf("mismatch reported %q", r.msg)
	}
}

func TestContainsAndNotContainsReportEachMiss(t *testing.T) {
	r := &recorder{}
	Contains(r, "alpha beta", "alpha", "beta")
	NotContains(r, "alpha beta", "gamma")
	if r.msg != "" {
		t.Fatalf("a clean text reported %q", r.msg)
	}
	Contains(r, "alpha", "alpha", "gamma")
	if !strings.Contains(r.msg, `missing "gamma"`) {
		t.Fatalf("missing text reported %q", r.msg)
	}
	r.msg = ""
	NotContains(r, "alpha", "alpha")
	if !strings.Contains(r.msg, `unexpected "alpha"`) {
		t.Fatalf("unwanted text reported %q", r.msg)
	}
}

func TestStubEngramRunsTheScriptFirstOnPathAndLogsToLOG(t *testing.T) {
	log := StubEngram(t, `echo "$*" >> "$LOG"`)
	if out, err := exec.Command("engram", "save", "a", "b").CombinedOutput(); err != nil {
		t.Fatalf("engram: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(log); strings.TrimSpace(string(got)) != "save a b" {
		t.Fatalf("log = %q", got)
	}
	if os.Getenv("DENDRITE_ENGRAM_BIN") != "" || os.Getenv("ENGRAM_DATA_DIR") == "" {
		t.Fatal("the override must be cleared and Engram's data isolated")
	}
}

func TestStubEngramAnswersExportItselfWithTheMemoriesATestSets(t *testing.T) {
	StubEngram(t, `exit 1`)
	file := filepath.Join(t.TempDir(), "e.json")
	if out, err := exec.Command("engram", "export", file).CombinedOutput(); err != nil {
		t.Fatalf("export: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(file); string(got) != `{"observations":[]}` {
		t.Fatalf("default export = %q", got)
	}
	t.Setenv("ENGRAM_EXPORT", `{"observations":[{"title":"x"}]}`)
	if out, err := exec.Command("engram", "export", file).CombinedOutput(); err != nil {
		t.Fatalf("export: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(file); !strings.Contains(string(got), `"title":"x"`) {
		t.Fatalf("export = %q", got)
	}
}
