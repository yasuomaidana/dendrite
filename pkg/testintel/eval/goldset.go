// Package eval measures Test Intelligence (DEN-957) against the labelled data in docs/specs/test-intel: the
// step->helper gold set mined from Dendrite, core-rs and rag-rs (DEN-952), and the cukereuse pairs.
package eval

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// GoldRow is one labelled step: the helper a test with this name actually calls, or none when it inlines its
// logic.
type GoldRow struct {
	Step       string  `json:"step"`
	Lang       string  `json:"lang"`
	Repo       string  `json:"repo"`
	GoldSymbol *string `json:"gold_symbol"`
	GoldFile   *string `json:"gold_file"`
	SourceFile string  `json:"source_file"`
}

// ReadGoldset decodes a JSON-lines gold set; unknown fields are an error, so the file and the type stay in step.
func ReadGoldset(r io.Reader) ([]GoldRow, error) { return readLines[GoldRow](r, "gold set", true) }

// readLines decodes one JSON object per line; what names the file in an error, and strict refuses unknown fields.
func readLines[T any](r io.Reader, what string, strict bool) ([]T, error) {
	var rows []T
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<16), 1<<20)
	for line := 1; sc.Scan(); line++ {
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		if strict {
			dec.DisallowUnknownFields()
		}
		var row T
		if err := dec.Decode(&row); err != nil {
			return nil, fmt.Errorf("%s line %d: %w", what, line, err)
		}
		rows = append(rows, row)
	}
	return rows, sc.Err()
}

// Spread orders items so that any prefix is spread over the whole list. A run that stops early, or measures only a
// sample, then covers every language and repository instead of the head of the file.
func Spread[T any](items []T) []T {
	n := len(items)
	if n == 0 {
		return nil
	}
	stride := n*618/1000 + 1
	for gcd(stride, n) != 1 {
		stride++
	}
	out := make([]T, n)
	for i := range out {
		out[i] = items[i*stride%n]
	}
	return out
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}
