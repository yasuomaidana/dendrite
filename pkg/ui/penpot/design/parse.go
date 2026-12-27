package design

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Caller runs a Penpot command; *rpc.Client is one.
type Caller interface {
	Call(ctx context.Context, command string, params, out any) error
}

// Read gets a file from Penpot.
func Read(ctx context.Context, c Caller, fileID string) (File, error) {
	var raw json.RawMessage
	if err := c.Call(ctx, "get-file", map[string]any{"id": fileID}, &raw); err != nil {
		return File{}, err
	}
	return Parse(raw)
}

const rootID = "00000000-0000-0000-0000-000000000000"

type rawFile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Revn int    `json:"revn"`
	Data struct {
		Pages        []string                 `json:"pages"`
		PagesIndex   map[string]rawPage       `json:"pagesIndex"`
		Components   map[string]rawComponent  `json:"components"`
		Colors       map[string]rawColor      `json:"colors"`
		Typographies map[string]rawTypography `json:"typographies"`
		TokensLib    tokensLib                `json:"tokensLib"`
	} `json:"data"`
}

type rawPage struct {
	Name    string           `json:"name"`
	Objects map[string]shape `json:"objects"`
}

type rawComponent struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Path              string `json:"path"`
	MainInstanceID    string `json:"mainInstanceId"`
	MainInstancePage  string `json:"mainInstancePage"`
	VariantID         string `json:"variantId"`
	Deleted           bool   `json:"deleted"`
	VariantProperties []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"variantProperties"`
}

type rawColor struct {
	Name    string   `json:"name"`
	Path    string   `json:"path"`
	Color   string   `json:"color"`
	Opacity *float64 `json:"opacity"`
}

// rawTypography has numbers or strings for the sizes, depending on who wrote them.
type rawTypography struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	FontFamily string `json:"fontFamily"`
	FontSize   any    `json:"fontSize"`
	LineHeight any    `json:"lineHeight"`
	FontWeight any    `json:"fontWeight"`
	FontStyle  string `json:"fontStyle"`
}

type shape struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Type          string            `json:"type"`
	Width         float64           `json:"width"`
	Height        float64           `json:"height"`
	Shapes        []string          `json:"shapes"`
	ComponentID   string            `json:"componentId"`
	ComponentFile string            `json:"componentFile"`
	AppliedTokens map[string]string `json:"appliedTokens"`
	Fills         any               `json:"fills"`
	Strokes       any               `json:"strokes"`
	Content       any               `json:"content"`
}

// Parse reads the JSON answer of get-file.
func Parse(data []byte) (File, error) {
	var raw rawFile
	if err := json.Unmarshal(data, &raw); err != nil {
		return File{}, fmt.Errorf("not a Penpot file: %w", err)
	}
	if raw.ID == "" {
		return File{}, errors.New("not a Penpot file: it has no id")
	}
	tokens, active, err := raw.Data.TokensLib.read()
	if err != nil {
		return File{}, err
	}
	f := File{ID: raw.ID, Name: raw.Name, Revn: raw.Revn, ActiveSets: active}
	assets := raw.assets()
	f.Tokens = append(tokens, sortedAssets(assets)...)
	var groups map[string]string
	f.Components, groups = raw.components()
	for _, id := range raw.Data.Pages {
		w := walker{file: raw.ID, pageID: id, page: raw.Data.PagesIndex[id], assets: assets, groups: groups, seen: map[string]bool{}}
		w.visit(rootID)
		f.Frames = append(f.Frames, w.frames...)
	}
	return f, nil
}

func assetName(path, name string) string {
	if path == "" {
		return name
	}
	return path + "/" + name
}

// assets are the colours and typographies of the file's library, by id.
func (raw rawFile) assets() map[string]Token {
	out := map[string]Token{}
	for id, c := range raw.Data.Colors {
		value := cmp.Or(c.Color, "gradient or image")
		if c.Opacity != nil && *c.Opacity < 1 {
			value += fmt.Sprintf(" %g%%", *c.Opacity*100)
		}
		out[id] = Token{Name: assetName(c.Path, c.Name), Type: "color", Value: value}
	}
	for id, t := range raw.Data.Typographies {
		value := fmt.Sprintf("%s %s/%s %s", t.FontFamily, valueText(t.FontSize), valueText(t.LineHeight), valueText(t.FontWeight))
		if t.FontStyle != "" && t.FontStyle != "normal" {
			value += " " + t.FontStyle
		}
		out[id] = Token{Name: assetName(t.Path, t.Name), Type: "typography", Value: value}
	}
	return out
}

func sortedAssets(assets map[string]Token) []Token {
	return slices.SortedFunc(maps.Values(assets), func(a, b Token) int {
		return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Value, b.Value))
	})
}

// components groups Penpot's components by their variant container. The map gives the Component id of each
// Penpot component id.
func (raw rawFile) components() ([]Component, map[string]string) {
	groups, byID := map[string]string{}, map[string]*Component{}
	for _, id := range slices.Sorted(maps.Keys(raw.Data.Components)) {
		c := raw.Data.Components[id]
		if c.Deleted {
			continue
		}
		groups[id] = cmp.Or(c.VariantID, id)
		group := byID[groups[id]]
		if group == nil {
			group = &Component{ID: groups[id], Name: assetName(c.Path, c.Name), PageID: c.MainInstancePage, FrameID: cmp.Or(c.VariantID, c.MainInstanceID)}
			byID[group.ID] = group
		}
		if c.VariantID != "" {
			group.addVariant(id, c)
		}
	}
	var out []Component
	for _, c := range byID {
		slices.SortFunc(c.Variants, func(a, b Variant) int {
			return cmp.Or(cmp.Compare(c.key(a), c.key(b)), cmp.Compare(a.ID, b.ID))
		})
		out = append(out, *c)
	}
	slices.SortFunc(out, func(a, b Component) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	return out, groups
}

func (c *Component) addVariant(id string, raw rawComponent) {
	v := Variant{ID: id, FrameID: raw.MainInstanceID, Values: map[string]string{}}
	for _, p := range raw.VariantProperties {
		v.Values[p.Name] = p.Value
		i := slices.IndexFunc(c.Props, func(have Prop) bool { return have.Name == p.Name })
		if i < 0 {
			i = len(c.Props)
			c.Props = append(c.Props, Prop{Name: p.Name})
		}
		if at, found := slices.BinarySearch(c.Props[i].Values, p.Value); !found {
			c.Props[i].Values = slices.Insert(c.Props[i].Values, at, p.Value)
		}
	}
	c.Variants = append(c.Variants, v)
}

// key orders the variants by their property values.
func (c *Component) key(v Variant) string {
	var parts []string
	for _, p := range c.Props {
		parts = append(parts, v.Values[p.Name])
	}
	return strings.Join(parts, "\x00")
}

// walker collects the boards of one page and what each uses.
type walker struct {
	file, pageID string
	page         rawPage
	assets       map[string]Token
	groups       map[string]string
	seen         map[string]bool
	frames       []Frame
}

type usage struct{ tokens, components map[string]bool }

// visit walks a shape and its children in page order, and returns what they use.
func (w *walker) visit(id string) usage {
	u := usage{map[string]bool{}, map[string]bool{}}
	s, ok := w.page.Objects[id]
	if !ok || w.seen[id] {
		return u
	}
	w.seen[id] = true
	at := len(w.frames)
	isBoard := s.Type == "frame" && id != rootID
	if isBoard {
		w.frames = append(w.frames, Frame{ID: id, Name: s.Name, PageID: w.pageID, Page: w.page.Name, Width: s.Width, Height: s.Height})
	}
	w.own(s, u)
	for _, child := range s.Shapes {
		c := w.visit(child)
		maps.Copy(u.tokens, c.tokens)
		maps.Copy(u.components, c.components)
	}
	if isBoard {
		w.frames[at].Tokens = slices.Sorted(maps.Keys(u.tokens))
		w.frames[at].Components = slices.Sorted(maps.Keys(u.components))
	}
	return u
}

// own adds what the shape itself uses.
func (w *walker) own(s shape, u usage) {
	for _, name := range s.AppliedTokens {
		u.tokens[name] = true
	}
	for _, v := range []any{s.Fills, s.Strokes, s.Content} {
		w.assetRefs(v, u)
	}
	if group := w.groups[s.ComponentID]; group != "" && (s.ComponentFile == "" || s.ComponentFile == w.file) {
		u.components[group] = true
	}
}

// assetRefs finds references to library colours and typographies in fills, strokes and text.
func (w *walker) assetRefs(v any, u usage) {
	switch v := v.(type) {
	case []any:
		for _, item := range v {
			w.assetRefs(item, u)
		}
	case map[string]any:
		for _, key := range []string{"fillColorRefId", "strokeColorRefId", "typographyRefId"} {
			id, _ := v[key].(string)
			if a, ok := w.assets[id]; ok {
				u.tokens[a.Name] = true
			}
		}
		w.assetRefs(v["fills"], u)
		w.assetRefs(v["children"], u)
	}
}
