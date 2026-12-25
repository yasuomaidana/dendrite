package design

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// tokensLib is Penpot's token library as get-file exports it: DTCG groups by set name, and $metadata.
type tokensLib map[string]json.RawMessage

type libMetadata struct {
	TokenSetOrder []string `json:"tokenSetOrder"`
	ActiveSets    []string `json:"activeSets"`
}

// read returns the tokens in set order, aliases resolved, and the active sets.
func (lib tokensLib) read() ([]Token, []string, error) {
	var meta libMetadata
	if raw, ok := lib["$metadata"]; ok {
		if err := json.Unmarshal(raw, &meta); err != nil {
			return nil, nil, fmt.Errorf("token metadata: %w", err)
		}
	}
	var tokens []Token
	for _, set := range lib.setNames(meta.TokenSetOrder) {
		var group map[string]any
		if err := json.Unmarshal(lib[set], &group); err != nil {
			return nil, nil, fmt.Errorf("token set %s: %w", set, err)
		}
		tokens = appendTokens(tokens, set, "", group)
	}
	resolved := make([]Token, len(tokens))
	for i, t := range tokens {
		left := maxResolved
		if r := resolve(tokens, meta.ActiveSets, t.Value, []string{t.Name}, &left); left >= 0 && r != t.Value {
			t.Resolved = r
		}
		resolved[i] = t
	}
	return resolved, meta.ActiveSets, nil
}

// setNames are the sets in the library's order; one the order does not mention comes last.
func (lib tokensLib) setNames(order []string) []string {
	names := slices.DeleteFunc(slices.Clone(order), func(n string) bool { return lib[n] == nil })
	for _, n := range slices.Sorted(maps.Keys(lib)) {
		if !strings.HasPrefix(n, "$") && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	return names
}

// appendTokens adds the tokens of a DTCG group, sorted by name. A node with a $value is a token.
func appendTokens(tokens []Token, set, prefix string, group map[string]any) []Token {
	for _, key := range slices.Sorted(maps.Keys(group)) {
		node, ok := group[key].(map[string]any)
		if !ok {
			continue
		}
		value, isToken := node["$value"]
		if !isToken {
			tokens = appendTokens(tokens, set, prefix+key+".", node)
			continue
		}
		tokens = append(tokens, Token{Name: prefix + key, Type: valueText(node["$type"]), Value: valueText(value),
			Set: set, Description: valueText(node["$description"])})
	}
	return tokens
}

// valueText writes a token value on one line: a list joined with commas, an object as JSON.
func valueText(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case []any:
		parts := make([]string, len(v))
		for i, item := range v {
			parts[i] = valueText(item)
		}
		return strings.Join(parts, ", ")
	}
	data, _ := json.Marshal(v) // v was decoded from JSON
	return string(data)
}

// Fields are the parts of a composite value (a typography, or a single shadow), each written like a value of its
// own; nil for a simple value.
func (t Token) Fields() map[string]string {
	var object map[string]any
	if json.Unmarshal([]byte(t.Value), &object) != nil || object == nil {
		return nil
	}
	fields := make(map[string]string, len(object))
	for name, v := range object {
		fields[name] = valueText(v)
	}
	return fields
}

var alias = regexp.MustCompile(`\{([^{}]+)\}`)

const (
	// maxAliasDepth bounds a chain of aliases.
	maxAliasDepth = 8
	// maxResolved bounds the text the aliases of one token bring in, in bytes: aliases of aliases multiply.
	maxResolved = 4096
)

// resolve replaces the aliases in value. One that is unknown or part of a loop stays as written; path is the
// chain of names being resolved. left is what may still be brought in; it ends below zero when that is not enough.
func resolve(tokens []Token, active []string, value string, path []string, left *int) string {
	return alias.ReplaceAllStringFunc(value, func(ref string) string {
		name := strings.TrimSpace(ref[1 : len(ref)-1])
		if *left < 0 || slices.Contains(path, name) || len(path) > maxAliasDepth {
			return ref
		}
		found := definitions(tokens, active, name)
		if len(found) == 0 {
			return ref
		}
		*left -= len(found[0].Value) + 1
		return resolve(tokens, active, found[0].Value, append(slices.Clone(path), name), left)
	})
}
