package eval

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Journal remembers every answer of an evaluation on disk, one JSON line each, so a stopped run resumes where it
// was instead of asking again. Keys name the whole input (model, text, helper pool), so a changed input is a new key.
type Journal struct {
	f    *os.File
	seen map[string]json.RawMessage
}

type journalLine struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

// OpenJournal reads the journal at path, creating it when missing. A line cut short by a stopped run is skipped.
func OpenJournal(path string) (*Journal, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	j := &Journal{f: f, seen: map[string]json.RawMessage{}}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<16), 64<<20)
	for sc.Scan() {
		var l journalLine
		if json.Unmarshal(sc.Bytes(), &l) == nil {
			j.seen[l.Key] = l.Value
		}
	}
	return j, sc.Err()
}

// Close closes the file.
func (j *Journal) Close() error { return j.f.Close() }

// put appends one answer. The leading newline ends a line that a stopped run left unfinished.
func (j *Journal) put(key string, value any) error {
	raw, _ := json.Marshal(value)
	line, _ := json.Marshal(journalLine{Key: key, Value: raw})
	if _, err := fmt.Fprintf(j.f, "\n%s\n", line); err != nil {
		return fmt.Errorf("journal: %w", err)
	}
	j.seen[key] = raw
	return nil
}

// Once returns the journal's answer for key, or asks for it and writes it down. A failure is returned, not kept.
func Once[T any](j *Journal, key string, ask func() (T, error)) (T, error) {
	var v T
	if raw, ok := j.seen[key]; ok && json.Unmarshal(raw, &v) == nil {
		return v, nil
	}
	v, err := ask()
	if err != nil {
		return v, err
	}
	return v, j.put(key, v)
}
