package hubport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/yasuomaidana/dendrite-mcp-hub/pkg/mcpserver"
	hub "github.com/yasuomaidana/dendrite-mcp-hub/pkg/penpot"

	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ui/penpot/penpottest"
	"Dendrite/pkg/ui/penpot/rpc"
)

// tools registers the tools for the Penpot at url and returns a function that calls one.
func tools(t *testing.T, url, token string) func(tool string, args map[string]any) (string, bool) {
	t.Helper()
	t.Setenv(rpc.BaseURLEnv, url)
	t.Setenv(rpc.TokenEnv, token)
	srv := mcpserver.NewServer(mcpserver.ServerConfig{})
	Register(srv)
	return func(tool string, args map[string]any) (string, bool) {
		t.Helper()
		handler, ok := srv.Handler(tool)
		if !ok {
			t.Fatalf("%s is not registered", tool)
		}
		res := testkit.Build(t, func() (*mcpserver.CallToolResult, error) { return handler(context.Background(), args) })
		return mcpserver.ContentText(res), res.IsError
	}
}

// answering is a Penpot that gives the body of answers for a command, and status with an empty body for any other.
func answering(t *testing.T, status int, answers map[string]string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := answers[path.Base(r.URL.Path)]
		if !ok {
			w.WriteHeader(status)
		}
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestTheToolsReadTheRecordedDesigns(t *testing.T) {
	srv := penpottest.Serve()
	defer srv.Close()
	penpottest.Check(t, tools(t, srv.URL, penpottest.Token))
}

// fileTools are the tools that read a file, with arguments that reach Penpot.
var fileTools = []string{"penpot_pages", "penpot_tokens", "penpot_tokens_css", "penpot_components", "penpot_frames", "penpot_frame"}

func TestAFailureSaysWhatIsWrongAndNeverTheToken(t *testing.T) {
	recorded := penpottest.Serve()
	defer recorded.Close()
	gone := httptest.NewServer(nil)
	gone.Close()
	for name, tc := range map[string]struct{ url, token, want string }{
		"no token":     {recorded.URL, "", "penpot is not configured"},
		"wrong token":  {recorded.URL, "wrong-token", "penpot refused the access token"},
		"down":         {gone.URL, "wrong-token", "penpot is unreachable"},
		"proxy only":   {answering(t, http.StatusBadGateway, nil), "wrong-token", "penpot is unreachable"},
		"broken":       {answering(t, http.StatusInternalServerError, nil), "wrong-token", "HTTP 500"},
		"not a Penpot": {answering(t, 0, map[string]string{"get-teams": "<html>", "get-file": "<html>"}), "wrong-token", "decoding answer"},
	} {
		t.Run(name, func(t *testing.T) {
			call := tools(t, tc.url, tc.token)
			for _, tool := range append(fileTools, "penpot_files") {
				got, failed := call(tool, map[string]any{"file_id": "f", "page_id": "p", "frame_id": "b"})
				testkit.Equal(t, tool+" is an error", failed, true)
				testkit.Contains(t, got, tc.want)
				testkit.NotContains(t, got, "wrong-token")
			}
		})
	}
}

func TestFilesNamesTheTeamOrProjectItCouldNotRead(t *testing.T) {
	answers := map[string]string{"get-teams": `[{"id":"t1","name":"Team"}]`}
	for _, want := range []string{"team t1", "project p1"} {
		got, failed := tools(t, answering(t, http.StatusNotFound, answers), "x")("penpot_files", nil)
		testkit.Equal(t, "is an error", failed, true)
		testkit.Contains(t, got, "not found in penpot: "+want)
		answers["get-projects"] = `[{"id":"p1","name":"Project"}]`
	}
}

const oddFile = `{"id":"f","name":"odd","data":{
 "pages":["p"],
 "components":{"c1":{"id":"c1","name":"Input","path":"Forms / Text","mainInstanceId":"b","mainInstancePage":"p"}},
 "pagesIndex":{"p":{"name":"P","objects":{
  "` + rootID + `":{"id":"` + rootID + `","type":"frame","shapes":["b","b"]},
  "b":{"id":"b","name":"B","type":"frame","layout":"grid","layoutGridDir":"column","layoutWrapType":"wrap","mainInstance":true,"componentId":"c1","shapes":["t","gone","b"]},
  "t":{"id":"t","name":"T","type":"text","content":{"type":"root","children":[{"type":"paragraph-set","children":[
    {"type":"paragraph","children":[{"text":"Hello "},{"text":"you"}]},{"type":"paragraph","children":[{"text":"Bye"}]}]}]}}
 }}}}}`

func TestAnOddFile(t *testing.T) {
	call := tools(t, answering(t, 0, map[string]string{"get-file": oddFile}), "x")
	at := map[string]any{"file_id": "f", "page_id": "p", "frame_id": "b"}

	components, _ := call("penpot_components", at)
	testkit.Contains(t, components, `"name":"Input","path":"Forms / Text"`)

	frames, _ := call("penpot_frames", at)
	testkit.Contains(t, frames, `"total":1`)

	frame, _ := call("penpot_frame", at)
	testkit.Contains(t, frame, `"layout":{"type":"grid","direction":"column","wrap":true`, `"text":"Hello you\nBye"`)
	testkit.NotContains(t, frame, "component_id", "gone") // the board is the component itself, not an instance of it
	testkit.Equal(t, "times the board is in its own tree", strings.Count(frame, `"id":"b"`), 1)
}

func TestExportNeedsASession(t *testing.T) {
	_, err := Port{}.ExportSVG(context.Background(), hub.Link{})
	testkit.Equal(t, "error", err, hub.ErrNeedsSession)
}

func TestVerify(t *testing.T) {
	recorded := penpottest.Serve()
	defer recorded.Close()
	late := 0
	starting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if late++; late == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		recorded.Config.Handler.ServeHTTP(w, r)
	}))
	defer starting.Close()
	gone := httptest.NewServer(nil)
	gone.Close()
	for name, tc := range map[string]struct {
		url, token string
		designs    int
		fails      string
	}{
		"answers":        {recorded.URL, penpottest.Token, 2, ""},
		"still starting": {starting.URL, penpottest.Token, 2, ""},
		"wrong token":    {recorded.URL, "wrong-token", 0, "penpot refused the access token"},
		"no token":       {recorded.URL, "", 0, "penpot is not configured"},
		"down":           {gone.URL, penpottest.Token, 0, "penpot is unreachable"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(rpc.BaseURLEnv, tc.url)
			t.Setenv(rpc.TokenEnv, tc.token)
			designs, err := Verify(context.Background(), 2*time.Second)
			testkit.Equal(t, "designs", designs, tc.designs)
			testkit.Equal(t, "fails", err != nil, tc.fails != "")
			testkit.Contains(t, fmt.Sprint(err), tc.fails)
		})
	}
}
