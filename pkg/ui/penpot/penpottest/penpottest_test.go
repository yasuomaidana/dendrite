package penpottest

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"Dendrite/pkg/testkit"
)

func ask(t *testing.T, url, token, body string) string {
	t.Helper()
	req := testkit.Build(t, func() (*http.Request, error) { return http.NewRequest(http.MethodPost, url, strings.NewReader(body)) })
	req.Header.Set("Authorization", "Token "+token)
	resp := testkit.Build(t, func() (*http.Response, error) { return http.DefaultClient.Do(req) })
	defer resp.Body.Close()
	return resp.Status + " " + string(testkit.Build(t, func() ([]byte, error) { return io.ReadAll(resp.Body) }))
}

func TestTheServerAnswersLikePenpot(t *testing.T) {
	srv := Serve()
	defer srv.Close()
	file := srv.URL + "/api/rpc/command/get-file"
	testkit.Contains(t, ask(t, srv.URL+"/api/rpc/command/get-teams", Token, `{}`), "200 OK", `"Default"`)
	testkit.Contains(t, ask(t, file, Token, `{"id":"`+Scratch+`"}`), "200 OK", `"dendrite-scratch"`)
	testkit.Contains(t, ask(t, file, Token, `{"id":"`+Unknown+`"}`), "404", "not-found")
	testkit.Contains(t, ask(t, file, "other", `{}`), "401", "authentication")
}

func TestCheckAsksEveryQuestion(t *testing.T) {
	next := 0
	Check(t, func(tool string, args map[string]any) (string, bool) {
		q := Questions[next]
		next++
		if q.Fails {
			return tool + ": " + q.Want, true
		}
		return q.Want, false
	})
	testkit.Equal(t, "questions asked", next, len(Questions))
}
