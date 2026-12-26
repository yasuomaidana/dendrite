package hubport

import (
	"cmp"
	"strings"

	hub "github.com/yasuomaidana/dendrite-mcp-hub/pkg/penpot"
)

// rootID is Penpot's root frame, which holds the boards of a page.
const rootID = "00000000-0000-0000-0000-000000000000"

// file is the part of get-file that describes the layers. design.Parse reads the rest.
type file struct {
	Data struct {
		Pages      []string        `json:"pages"`
		PagesIndex map[string]page `json:"pagesIndex"`
	} `json:"data"`
}

type page struct {
	Name    string           `json:"name"`
	Objects map[string]shape `json:"objects"`
}

type shape struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Type          string            `json:"type"`
	Box           box               `json:"selrect"`
	Shapes        []string          `json:"shapes"`
	ComponentID   string            `json:"componentId"`
	MainInstance  bool              `json:"mainInstance"`
	AppliedTokens map[string]string `json:"appliedTokens"`
	Content       any               `json:"content"`

	Layout  string `json:"layout"`
	FlexDir string `json:"layoutFlexDir"`
	GridDir string `json:"layoutGridDir"`
	Wrap    string `json:"layoutWrapType"`
	Align   string `json:"layoutAlignItems"`
	Justify string `json:"layoutJustifyContent"`
	Gap     struct {
		Row    float64 `json:"rowGap"`
		Column float64 `json:"columnGap"`
	} `json:"layoutGap"`
	Padding struct {
		Top    float64 `json:"p1"`
		Right  float64 `json:"p2"`
		Bottom float64 `json:"p3"`
		Left   float64 `json:"p4"`
	} `json:"layoutPadding"`
}

// box is where a shape is on the page.
type box struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// boards are the boards of the page in page order, nested ones included, without their layers.
func (p page) boards() []hub.Layer {
	var out []hub.Layer
	seen := map[string]bool{}
	var visit func(id string)
	visit = func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		parent := p.Objects[id]
		for _, child := range parent.Shapes {
			if s := p.Objects[child]; s.Type == "frame" && !seen[child] {
				out = append(out, s.layer(parent))
			}
			visit(child)
		}
	}
	visit(rootID)
	return out
}

// layer is a shape and everything in it. A shape that is missing or was seen before is left out.
func (p page) layer(id string, parent shape, seen map[string]bool) hub.Layer {
	seen[id] = true
	s := p.Objects[id]
	out := s.layer(parent)
	for _, child := range s.Shapes {
		if _, ok := p.Objects[child]; ok && !seen[child] {
			out.Layers = append(out.Layers, p.layer(child, s, seen))
		}
	}
	return out
}

// layer is the shape alone. Penpot's positions are absolute, a layer's are relative to its parent.
func (s shape) layer(parent shape) hub.Layer {
	out := hub.Layer{ID: s.ID, Name: s.Name, Type: s.Type, X: s.Box.X - parent.Box.X, Y: s.Box.Y - parent.Box.Y,
		Width: s.Box.Width, Height: s.Box.Height, Text: text(s.Content), Tokens: s.AppliedTokens}
	if !s.MainInstance {
		out.ComponentID = s.ComponentID
	}
	if s.Layout != "" {
		out.Layout = &hub.Layout{Type: s.Layout, Direction: cmp.Or(s.FlexDir, s.GridDir), Wrap: s.Wrap == "wrap",
			Align: s.Align, Justify: s.Justify, RowGap: s.Gap.Row, ColumnGap: s.Gap.Column,
			Padding: []float64{s.Padding.Top, s.Padding.Right, s.Padding.Bottom, s.Padding.Left}}
	}
	return out
}

// text is the text of a text shape, a tree of paragraphs, with one line for each paragraph.
func text(content any) string {
	node, _ := content.(map[string]any)
	if own, ok := node["text"].(string); ok {
		return own
	}
	children, _ := node["children"].([]any)
	parts := make([]string, len(children))
	for i, child := range children {
		parts[i] = text(child)
	}
	between := ""
	if node["type"] == "paragraph-set" {
		between = "\n"
	}
	return strings.Join(parts, between)
}
