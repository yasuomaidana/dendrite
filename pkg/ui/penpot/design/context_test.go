package design

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ui/penpot/rpc"
)

// penpotAt answers get-file with files by id (404 for others) and counts the calls.
func penpotAt(t *testing.T, files map[string]string) (open func() (Caller, error), calls *int) {
	t.Helper()
	calls = new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls++
		var in struct{ ID string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		body, ok := files[in.ID]
		if !ok || r.URL.Path != "/api/rpc/command/get-file" {
			w.WriteHeader(http.StatusNotFound)
			body = `{"type":"not-found","hint":"not\nfound"}`
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return func() (Caller, error) { return rpc.New(srv.URL, "secret-token", srv.Client()) }, calls
}

func text(c *Context) string {
	var b strings.Builder
	c.WriteText(&b)
	return b.String()
}

// loadLive loads a board, the whole file, a deleted board and an unknown file from the captured design.
func loadLive(t *testing.T) *Context {
	t.Helper()
	open, calls := penpotAt(t, map[string]string{liveFile: string(liveJSON(t))})
	c := Load(context.Background(), []Link{
		{URL: "http://p/1", FileID: liveFile, FrameID: livePrim, AC: "AC-2"},
		{URL: "http://p/2", FileID: liveFile},
		{URL: "http://p/3", FileID: liveFile, FrameID: missing},
		{URL: "http://p/4", FileID: missing},
	}, open)
	if *calls != 2 || c.Note != "" || len(c.Links) != 4 {
		t.Fatalf("%d calls, context %+v", *calls, c)
	}
	return c
}

func TestLoadGivesTheDesignOfALinkedBoard(t *testing.T) {
	board := loadLive(t).Links[0]
	want := &Frame{ID: livePrim, Name: "Button", PageID: livePage, Page: "Page 1", Width: 120, Height: 40}
	if !reflect.DeepEqual(board.Frame, want) || board.File != "dendrite-scratch" || board.Revn != 16 {
		t.Errorf("board = %+v", board)
	}
	if len(board.Tokens) != 5 || len(board.Components) != 1 || board.Components[0].Variants != nil {
		t.Errorf("the board uses %+v and %+v", board.Tokens, board.Components)
	}
}

func TestLoadGivesTheWholeOfALinkedFile(t *testing.T) {
	if whole := loadLive(t).Links[1]; whole.Frame != nil || len(whole.Tokens) != 10 || len(whole.Components) != 1 {
		t.Errorf("file = %+v", whole)
	}
}

func TestTheDesignPrintsAsTextAndJSON(t *testing.T) {
	c := loadLive(t)
	out := text(c)
	for _, want := range []string{
		"\nDesign:\n", "  - [AC-2] board Button (120x40, Page 1) of dendrite-scratch: http://p/1\n",
		"color.on-primary = {color.white} -> #FFFFFF (color, brand)", "Brand/Accent = #FF6600 (color)", "    components: Button (variant: ghost|primary)\n",
		"  - file dendrite-scratch: http://p/2\n",
		"    note: board " + missing + " is not in dendrite-scratch any more\n", "    note: penpot rpc get-file: HTTP 404 not-found: not found\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("text lacks %q:\n%s", want, out)
		}
	}
	if data, _ := json.Marshal(c); !strings.Contains(string(data), `"url":"http://p/1"`) || !strings.Contains(string(data), `"name":"color.primary"`) {
		t.Errorf("json = %s", data)
	}
}

func TestNoLinksMeansNoContextAndNoCall(t *testing.T) {
	c := Load(context.Background(), nil, func() (Caller, error) {
		t.Error("Penpot was opened for a ticket without a link")
		return nil, nil
	})
	if c != nil || text(c) != "" {
		t.Errorf("context = %+v", c)
	}
}

func TestPenpotDownOrNoTokenIsOneNote(t *testing.T) {
	links := []Link{{URL: "http://p/1", FileID: liveFile}, {URL: "http://p/2", FileID: missing}}
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	for name, c := range map[string]struct {
		open func() (Caller, error)
		want string
	}{
		"no token": {func() (Caller, error) { return rpc.New("", "", nil) }, "PENPOT_ACCESS_TOKEN is empty"},
		"down":     {func() (Caller, error) { return rpc.New(down.URL, "secret-token", nil) }, "refused"},
	} {
		got := Load(context.Background(), links, c.open)
		if !strings.Contains(got.Note, c.want) || strings.Contains(got.Note, "\n") || strings.Contains(got.Note, "secret-token") {
			t.Errorf("%s: note = %q", name, got.Note)
		}
		out := text(got)
		if strings.Count(out, "note:") != 1 || !strings.Contains(out, "http://p/1\n") || !strings.Contains(out, "http://p/2\n") {
			t.Errorf("%s: text =\n%s", name, out)
		}
	}
}

func TestLongDesignsAreCutAndUnsafeTextIsFlattened(t *testing.T) {
	var toks, comps []string
	for i := range 45 {
		toks = append(toks, fmt.Sprintf(`"t%02d":{"$value":"1","$type":"number"}`, i))
		comps = append(comps, fmt.Sprintf(`"c%02d":{"id":"c%02d","name":"C%02d"}`, i, i, i))
	}
	used := `"00000000-0000-0000-0000-000000000000":{"shapes":["x"]},"x":{"id":"x","type":"frame","name":"evil\n\u001b[31mname","appliedTokens":{"fill":"from.library"}}`
	body := `{"id":"f","name":"F","data":{"tokensLib":{"s":{` + strings.Join(toks, ",") + `}},"components":{` + strings.Join(comps, ",") + `},"pages":["p"],"pagesIndex":{"p":{"objects":{` + used + `}}}}}`
	open, _ := penpotAt(t, map[string]string{"f": body})
	c := Load(context.Background(), []Link{{FileID: "f"}, {FileID: "f", FrameID: "x"}}, open)
	if l := c.Links[0]; len(l.Tokens) != 40 || l.MoreTokens != 5 || len(l.Components) != 20 || l.MoreComponents != 25 {
		t.Errorf("cut to %d (+%d) tokens and %d (+%d) components", len(l.Tokens), l.MoreTokens, len(l.Components), l.MoreComponents)
	}
	out := text(c)
	for _, want := range []string{"; and 5 more\n", "; and 25 more\n", "board evil [31mname", "tokens: from.library (defined in a shared library)\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("text lacks %q:\n%s", want, out)
		}
	}
	if got := OneLine(strings.Repeat("é", 500)); len([]rune(got)) != maxLine+1 {
		t.Errorf("a long line keeps %d characters", len([]rune(got)))
	}
}

// answering is a Caller whose answer is not a Penpot file.
type answering string

func (a answering) Call(_ context.Context, _ string, _, out any) error {
	*out.(*json.RawMessage) = json.RawMessage(a)
	return nil
}

func TestReadReportsAnAnswerThatIsNoFile(t *testing.T) {
	_, err := Read(context.Background(), answering(`{}`), "f")
	if err == nil || errors.As(err, new(*rpc.Error)) {
		t.Errorf("err = %v", err)
	}
}

func TestUnavailableLinksAreANote(t *testing.T) {
	c := Unavailable(errors.New("broken\nstore"))
	if out := text(c); c.Links == nil || !strings.Contains(out, "note: Penpot links not read: broken store\n") {
		t.Errorf("%+v: %s", c, out)
	}
}

func TestNameKeyIsTheSameInEveryNotation(t *testing.T) {
	for want, names := range map[string][]string{
		"coloronprimary": {"color.on-primary", "--color-on-primary", "Color/OnPrimary"},
		"iconbutton2":    {"IconButton2", "icon-button-2", "Icon Button 2"},
		"space1-5":       {"space.1-5", "--space-1-5", "Space/1.5", "space 1 - 5"},
		"space15":        {"space.15", "--space-15", "Space15"},
		"text2xl":        {"text.2xl", "--text-2-xl", "Text2XL"},
		"größe":          {"Größe", "GRÖßE"},
		"":               {"", "--"},
	} {
		for _, name := range names {
			testkit.Equal(t, name, NameKey(name), want)
		}
	}
}
