package eval

import (
	"os"
	"strings"
	"testing"
)

func readGoldset(t *testing.T) []GoldRow {
	t.Helper()
	f, err := os.Open("../../../docs/specs/test-intel/goldset.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := ReadGoldset(f)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// TestGoldsetSchema holds the committed gold set to the DEN-952 bar: at least 150 rows, at least 20% NONE, Go and
// Rust each at least a quarter of the rows (TypeScript rows come from private projects and stay local), and
// every bound row naming the file of its helper.
func TestGoldsetSchema(t *testing.T) {
	rows := readGoldset(t)
	if len(rows) < 150 {
		t.Fatalf("%d rows, want at least 150", len(rows))
	}
	none, perLang := 0, map[string]int{}
	for i, r := range rows {
		perLang[r.Lang]++
		if r.GoldSymbol == nil {
			none++
		}
		if !complete(r) {
			t.Errorf("row %d is incomplete: %+v", i+1, r)
		}
	}
	if 5*none < len(rows) {
		t.Errorf("%d NONE rows of %d, want at least 20%%", none, len(rows))
	}
	checkLanguages(t, perLang, len(rows))
}

// complete reports whether a row has its step, origin and, when bound, both the helper and its file.
func complete(r GoldRow) bool {
	return strings.TrimSpace(r.Step) != "" && r.Repo != "" && r.SourceFile != "" && (r.GoldSymbol == nil) == (r.GoldFile == nil)
}

func checkLanguages(t *testing.T, perLang map[string]int, total int) {
	t.Helper()
	for _, lang := range []string{"go", "rust"} {
		if 4*perLang[lang] < total {
			t.Errorf("%s has %d rows of %d, want at least a quarter", lang, perLang[lang], total)
		}
	}
}

func TestReadGoldsetRejectsUnknownFields(t *testing.T) {
	rows, err := ReadGoldset(strings.NewReader(`{"step":"a b","lang":"go","repo":"r","gold_symbol":null,"gold_file":null,"source_file":"f"}` + "\n" + `{"step":"x","extra":1}`))
	if err == nil || !strings.Contains(err.Error(), "line 2") || rows != nil {
		t.Errorf("rows %v, err %v; want a line 2 error", rows, err)
	}
}

// TestSpread keeps every row and makes a prefix cover both languages, which the file lists one after the other.
func TestSpread(t *testing.T) {
	rows := readGoldset(t)
	spread := Spread(rows)
	seen, perLang := map[string]bool{}, map[string]int{}
	for i, r := range spread {
		seen[r.Repo+r.SourceFile+r.Step] = true
		if i < 40 {
			perLang[r.Lang]++
		}
	}
	if len(spread) != len(rows) || len(seen) < len(rows)-1 {
		t.Errorf("%d rows, %d different, of %d", len(spread), len(seen), len(rows))
	}
	if perLang["go"] < 15 || perLang["rust"] < 15 {
		t.Errorf("the first 40 rows are %v", perLang)
	}
	if two := Spread([]int{1, 2}); len(two) != 2 || two[0] == two[1] {
		t.Errorf("two rows spread to %v", two)
	}
	if Spread([]int{}) != nil {
		t.Error("nothing spreads to nothing")
	}
}
