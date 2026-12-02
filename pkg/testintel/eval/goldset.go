// Package eval measures Test Intelligence (DEN-957) against the labelled data in docs/specs/test-intel: the
// step->helper gold set mined from Dendrite, core-rs, rag-rs and MAPI (DEN-952), and the cukereuse pairs.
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
func ReadGoldset(r io.Reader) ([]GoldRow, error) {
	var rows []GoldRow
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<16), 1<<20)
	for line := 1; sc.Scan(); line++ {
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		dec.DisallowUnknownFields()
		var row GoldRow
		if err := dec.Decode(&row); err != nil {
			return nil, fmt.Errorf("gold set line %d: %w", line, err)
		}
		rows = append(rows, row)
	}
	return rows, sc.Err()
}
