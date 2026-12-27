package design

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var uuid = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// ParseURL reads a workspace or view link copied from Penpot, in the query form of today
// (#/workspace?file-id=...&board-id=...) or the older path form (#/workspace/<project>/<file>?page-id=...).
func ParseURL(raw string) (Link, error) {
	raw = strings.TrimSpace(raw)
	path, query, err := route(raw)
	if err != nil {
		return Link{}, err
	}
	file := query.Get("file-id")
	if file == "" {
		file = path[len(path)-1]
	}
	l := Link{URL: raw, FileID: strings.ToLower(file), PageID: strings.ToLower(query.Get("page-id")),
		FrameID: strings.ToLower(query.Get("board-id") + query.Get("frame-id"))}
	switch {
	case !uuid.MatchString(l.FileID):
		return Link{}, errors.New("the link names no Penpot file: open the board in Penpot and copy its link")
	case l.PageID != "" && !uuid.MatchString(l.PageID):
		return Link{}, fmt.Errorf("%q is not a Penpot page id", l.PageID)
	case strings.Contains(l.FrameID, ","):
		return Link{}, errors.New("the link selects several boards: select one board and copy its link")
	case l.FrameID != "" && !uuid.MatchString(l.FrameID):
		return Link{}, fmt.Errorf("%q is not a Penpot board id", l.FrameID)
	}
	return l, nil
}

// route splits the part of a Penpot link after # into its path and its query.
func route(raw string) ([]string, url.Values, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, nil, errors.New("not a link")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, nil, errors.New("a Penpot link starts with http:// or https://")
	}
	head, tail, _ := strings.Cut(u.EscapedFragment(), "?")
	path := strings.Split(strings.Trim(head, "/"), "/")
	if path[0] != "workspace" && path[0] != "view" {
		return nil, nil, errors.New("not a Penpot workspace or view link")
	}
	query, err := url.ParseQuery(tail)
	if err != nil {
		return nil, nil, errors.New("not a link: its query cannot be read")
	}
	return path, query, nil
}
