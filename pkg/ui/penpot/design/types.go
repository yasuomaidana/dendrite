// Package design reads a Penpot file into the few things code cares about (design tokens, components and
// boards) and gives a ticket the design its links point to. docs/specs/penpot/README.md is the contract.
package design

import (
	"slices"
	"time"
)

// File is one Penpot file.
type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Revn grows with every change, so an equal Revn means an equal file.
	Revn int `json:"revn"`
	// ActiveSets are the token sets that apply now, in order.
	ActiveSets []string    `json:"active_sets,omitempty"`
	Tokens     []Token     `json:"tokens"`
	Components []Component `json:"components"`
	Frames     []Frame     `json:"frames"`
}

// Token is a design token, or a colour or typography of the file's library (Set is empty then).
type Token struct {
	Name  string `json:"name"`
	Type  string `json:"type,omitempty"`
	Value string `json:"value,omitempty"`
	// Resolved is Value with its aliases replaced, when that differs.
	Resolved    string `json:"resolved,omitempty"`
	Set         string `json:"set,omitempty"`
	Description string `json:"description,omitempty"`
}

// Component is a component with all its variants, what a developer calls one component.
type Component struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	PageID   string    `json:"page_id"`
	FrameID  string    `json:"frame_id"`
	Props    []Prop    `json:"props,omitempty"`
	Variants []Variant `json:"variants,omitempty"`
}

// Prop is a variant property and the values it takes.
type Prop struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

// Variant is one Penpot component of a Component; ID is what a write must address.
type Variant struct {
	ID      string            `json:"id"`
	FrameID string            `json:"frame_id"`
	Values  map[string]string `json:"values"`
}

// Frame is a board. Tokens and Components are what it and everything in it use.
type Frame struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	PageID     string   `json:"page_id"`
	Page       string   `json:"page"`
	Width      float64  `json:"width"`
	Height     float64  `json:"height"`
	Tokens     []string `json:"tokens,omitempty"`
	Components []string `json:"components,omitempty"`
}

// Link is a Penpot board (or a whole file, without FrameID) attached to a ticket.
type Link struct {
	URL     string `json:"url"`
	FileID  string `json:"file_id"`
	PageID  string `json:"page_id,omitempty"`
	FrameID string `json:"frame_id,omitempty"`
	// AC is the acceptance criterion the link belongs to, such as AC-2.
	AC       string    `json:"ac,omitempty"`
	LinkedAt time.Time `json:"linked_at"`
}

// SameTarget says whether both links attach the same design to the same criterion.
func (l Link) SameTarget(o Link) bool {
	return l.FileID == o.FileID && l.FrameID == o.FrameID && l.AC == o.AC
}

// Definitions are the definitions of the token name that count: the one of the last active set that has it,
// else every one, in set order.
func (f File) Definitions(name string) []Token {
	return definitions(f.Tokens, f.ActiveSets, name)
}

func definitions(tokens []Token, active []string, name string) []Token {
	var all, inForce []Token
	for _, t := range tokens {
		if t.Name != name {
			continue
		}
		all = append(all, t)
		if slices.Contains(active, t.Set) {
			inForce = []Token{t}
		}
	}
	if inForce != nil {
		return inForce
	}
	return all
}
