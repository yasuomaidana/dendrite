package design

import (
	"strings"
	"testing"
)

func TestParseURLReadsTheLinksPenpotCopies(t *testing.T) {
	const file, page, board = liveFile, livePage, livePrim
	for _, c := range []struct{ name, url, page, frame string }{
		{"workspace", "http://localhost:9000/#/workspace?team-id=" + missing + "&file-id=" + file + "&page-id=" + page + "&board-id=" + board, page, board},
		{"view", "https://design.example/#/view?file-id=" + file + "&page-id=" + page + "&section=interactions&frame-id=" + board + "&index=0", page, board},
		{"older workspace", "http://localhost:9000/#/workspace/" + missing + "/" + file + "?page-id=" + page, page, ""},
		{"older view", "http://localhost:9000/#/view/" + file + "?frame-id=" + strings.ToUpper(board), "", board},
		{"whole file", " http://localhost:9000/#/workspace?file-id=" + file + " ", "", ""},
	} {
		l, err := ParseURL(c.url)
		if err != nil || l.FileID != file || l.PageID != c.page || l.FrameID != c.frame || l.URL != strings.TrimSpace(c.url) {
			t.Errorf("%s: %+v, %v", c.name, l, err)
		}
	}
}

func TestParseURLRefusesOtherLinks(t *testing.T) {
	const base = "http://localhost:9000/#/workspace"
	for name, c := range map[string]struct{ url, want string }{
		"not a URL":       {"http://[", "not a link"},
		"other scheme":    {"file:///x#/workspace?file-id=" + liveFile, "http"},
		"another site":    {"http://localhost:9000/dashboard", "not a Penpot"},
		"dashboard":       {"http://localhost:9000/#/dashboard/recent?team-id=" + missing, "not a Penpot"},
		"bad query":       {base + "?file-id=%zz", "not a link"},
		"bad separator":   {base + "?file-id=x;y", "query"},
		"no file":         {base + "?page-id=" + livePage, "file"},
		"invented link":   {base + "/dendrite/project/ui?frame=button", "file"},
		"page is no id":   {base + "?file-id=" + liveFile + "&page-id=one", "page"},
		"two boards":      {base + "?file-id=" + liveFile + "&board-id=" + livePrim + "," + liveButton, "one board"},
		"board is no id":  {base + "?file-id=" + liveFile + "&board-id=x", "board"},
		"file is no uuid": {base + "?file-id=x", "file"},
	} {
		if l, err := ParseURL(c.url); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %+v, %v", name, l, err)
		}
	}
}

func TestSameTarget(t *testing.T) {
	a := Link{FileID: "f", FrameID: "b", AC: "AC-1", URL: "one"}
	b := a
	b.URL = "two"
	if !a.SameTarget(b) {
		t.Error("the URL text does not matter")
	}
	b.AC = "AC-2"
	if a.SameTarget(b) {
		t.Error("another criterion is another link")
	}
}
