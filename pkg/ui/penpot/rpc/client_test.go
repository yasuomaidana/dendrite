package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const secret = "tok-secret-123"

// penpotServer answers each command with a canned body and records what it was sent.
type penpotServer struct {
	t       *testing.T
	answers map[string]string
	status  map[string]int
	seen    map[string]map[string]any
}

func (f *penpotServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	command := strings.TrimPrefix(r.URL.Path, "/api/rpc/command/")
	if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Token "+secret || r.Header.Get("Accept") != "application/json" {
		f.t.Errorf("%s: method %s auth %q accept %q", command, r.Method, r.Header.Get("Authorization"), r.Header.Get("Accept"))
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.seen[command] = body
	if s := f.status[command]; s != 0 {
		w.WriteHeader(s)
	}
	_, _ = w.Write([]byte(f.answers[command]))
}

func newClient(t *testing.T, answers map[string]string, status map[string]int) (*Client, *penpotServer) {
	t.Helper()
	f := &penpotServer{t: t, answers: answers, status: status, seen: map[string]map[string]any{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c, err := New(srv.URL+"/", secret, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	return c, f
}

var typedAnswers = map[string]string{
	"get-profile":  `{"id":"u1","email":"dev@dendrite.ai","fullname":"Dev"}`,
	"get-teams":    `[{"id":"t1","name":"Default"}]`,
	"get-projects": `[{"id":"p1","name":"UI","teamId":"t1"}]`,
	"get-file":     `{"id":"f1","name":"Library","revn":7,"vern":0,"data":{"pages":[]}}`,
	"update-file":  ``,

	"get-project-files": `[{"id":"f1","name":"Library","revn":7,"vern":3}]`,
}

func TestReadCommandsDecodeTheirAnswers(t *testing.T) {
	c, _ := newClient(t, typedAnswers, nil)
	ctx := context.Background()
	if p, err := c.GetProfile(ctx); err != nil || p.Email != "dev@dendrite.ai" {
		t.Fatalf("profile %+v %v", p, err)
	}
	if teams, err := c.GetTeams(ctx); err != nil || len(teams) != 1 || teams[0].Name != "Default" {
		t.Fatalf("teams %+v %v", teams, err)
	}
	if projects, err := c.GetProjects(ctx, "t1"); err != nil || projects[0].TeamID != "t1" {
		t.Fatalf("projects %+v %v", projects, err)
	}
}

func TestFileCommandsDecodeTheirAnswers(t *testing.T) {
	c, _ := newClient(t, typedAnswers, nil)
	ctx := context.Background()
	if files, err := c.GetProjectFiles(ctx, "p1"); err != nil || len(files) != 1 || files[0].Name != "Library" || files[0].Revn != 7 || files[0].Vern != 3 {
		t.Fatalf("project files %+v %v", files, err)
	}
	if file, err := c.GetFile(ctx, "f1"); err != nil || file.Revn != 7 {
		t.Fatalf("file %+v %v", file, err)
	}
}

func TestCommandsSendCamelCaseParams(t *testing.T) {
	c, f := newClient(t, typedAnswers, nil)
	ctx := context.Background()
	_, _ = c.GetProfile(ctx)
	_, _ = c.GetProjects(ctx, "t1")
	_, _ = c.GetProjectFiles(ctx, "p1")
	_, _ = c.GetFile(ctx, "f1")
	changes := []map[string]any{{"type": "mod-obj"}}
	if err := c.UpdateFile(ctx, UpdateFileParams{ID: "f1", SessionID: "s", Revn: 7, Changes: changes}); err != nil {
		t.Fatal(err)
	}
	if f.seen["get-projects"]["teamId"] != "t1" || f.seen["get-file"]["id"] != "f1" {
		t.Errorf("params %v %v", f.seen["get-projects"], f.seen["get-file"])
	}
	if f.seen["get-project-files"]["projectId"] != "p1" {
		t.Errorf("get-project-files body %v", f.seen["get-project-files"])
	}
	if got := f.seen["update-file"]; got["sessionId"] != "s" || got["revn"] != float64(7) {
		t.Errorf("update-file body %v", got)
	}
	if got := f.seen["get-profile"]; got == nil || len(got) != 0 {
		t.Errorf("a command without params sends an empty object, got %v", got)
	}
}

func TestATruncatedAnswerIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("abc"))
	}))
	t.Cleanup(srv.Close)
	c, _ := New(srv.URL, secret, srv.Client())
	if _, err := c.GetProfile(context.Background()); err == nil || !strings.Contains(err.Error(), "reading answer") {
		t.Fatalf("err = %v", err)
	}
}

func TestFailuresCarryPenpotsTypeAndHintButNeverTheToken(t *testing.T) {
	c, _ := newClient(t, map[string]string{
		"get-profile": `{"type":"authentication","hint":"token expired"}`,
		"get-teams":   `<html>bad gateway</html>`,
	}, map[string]int{"get-profile": 401, "get-teams": 502})

	_, err := c.GetProfile(context.Background())
	var rpcErr *Error
	if !errors.As(err, &rpcErr) || rpcErr.Status != 401 || rpcErr.Type != "authentication" || !strings.Contains(err.Error(), "token expired") {
		t.Fatalf("err = %v", err)
	}
	_, err = c.GetTeams(context.Background())
	if !errors.As(err, &rpcErr) || rpcErr.Status != 502 || rpcErr.Type != "" || strings.Contains(err.Error(), secret) {
		t.Fatalf("non-JSON failure = %v", err)
	}
}

func TestTransportAndDecodeErrors(t *testing.T) {
	c, _ := newClient(t, map[string]string{"get-profile": `not json`}, nil)
	if _, err := c.GetProfile(context.Background()); err == nil || !strings.Contains(err.Error(), "decoding") {
		t.Fatalf("decode err = %v", err)
	}
	if err := c.Call(context.Background(), "x", make(chan int), nil); err == nil {
		t.Fatal("unmarshalable params must fail")
	}
	if err := c.Call(context.Background(), "bad\x7f", nil, nil); err == nil {
		t.Fatal("a bad URL must fail")
	}
	down, _ := New("http://127.0.0.1:1", secret, nil)
	err := down.Call(context.Background(), "get-profile", nil, nil)
	if !errors.Is(err, ErrUnreachable) || strings.Contains(err.Error(), secret) {
		t.Fatalf("unreachable err = %v", err)
	}
}

func TestRedactHidesTheToken(t *testing.T) {
	if got := redact(errors.New("dial "+secret+" failed"), secret).Error(); strings.Contains(got, secret) {
		t.Fatalf("token leaked: %s", got)
	}
}

func TestNewNeedsATokenAndDefaultsTheBaseURL(t *testing.T) {
	if _, err := New("", "  ", nil); !errors.Is(err, ErrNoToken) {
		t.Fatalf("err = %v", err)
	}
	c, err := New("", secret, nil)
	if err != nil || c.baseURL != DefaultBaseURL || c.http == nil {
		t.Fatalf("client %+v err %v", c, err)
	}
}

func TestNewFromEnvReadsTheSlots(t *testing.T) {
	t.Setenv(TokenEnv, "")
	if _, err := NewFromEnv(); !errors.Is(err, ErrNoToken) {
		t.Fatalf("empty slot err = %v", err)
	}
	t.Setenv(TokenEnv, secret)
	t.Setenv(BaseURLEnv, "http://example.invalid/")
	c, err := NewFromEnv()
	if err != nil || c.baseURL != "http://example.invalid" {
		t.Fatalf("client %+v err %v", c, err)
	}
}

func TestEmptyAnswerIsFineWhenOutIsRequested(t *testing.T) {
	c, _ := newClient(t, map[string]string{"get-profile": ``}, nil)
	var p Profile
	if err := c.Call(context.Background(), "get-profile", nil, &p); err != nil {
		t.Fatal(err)
	}
}

func TestAnAnswerOverTheLimitIsNamedAsSuch(t *testing.T) {
	prev := maxBody
	maxBody = 10
	t.Cleanup(func() { maxBody = prev })
	c, _ := newClient(t, map[string]string{"fits": `"12345678"`, "too-big": `"123456789"`}, nil)
	var s string
	if err := c.Call(context.Background(), "fits", nil, &s); err != nil || s != "12345678" {
		t.Errorf("fits: %q, %v", s, err)
	}
	if err := c.Call(context.Background(), "too-big", nil, &s); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("too big: %v", err)
	}
}
