// Package penpottest gives tests a Penpot to read: a local server that repeats what a real Penpot 2.18.3 answered
// for the designs "dendrite-scratch" and "dendrite-scratch-hub", and what the penpot_* tools must say about them.
// The live tests ask the same questions to a running Penpot.
package penpottest

import (
	"embed"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path"

	"Dendrite/pkg/testkit"
)

// Token is the only access token the server of Serve accepts.
const Token = "replayed-access-token"

// The two designs, and an id that Penpot does not know.
const (
	Scratch    = "f7dcf6aa-eeea-81a8-8009-25867ec1bf36"
	ScratchHub = "f7dcf6aa-eeea-81a8-8009-259eab5c8062"
	Unknown    = "00000000-0000-4000-8000-000000000001"
)

//go:embed testdata/*.json
var recorded embed.FS

// Serve starts the server. The caller closes it.
func Serve() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(answer))
}

// answer gives the recorded answer of an RPC command, in the way Penpot does.
func answer(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Token "+Token {
		refuse(w, http.StatusUnauthorized, `{"type":"authentication","hint":"authentication required"}`)
		return
	}
	name := path.Base(r.URL.Path)
	if name == "get-file" {
		var params struct{ ID string }
		_ = json.NewDecoder(r.Body).Decode(&params)
		name += "-" + params.ID
	}
	data, err := recorded.ReadFile("testdata/" + name + ".json")
	if err != nil {
		refuse(w, http.StatusNotFound, `{"type":"not-found","hint":"no such object"}`)
		return
	}
	_, _ = w.Write(data)
}

func refuse(w http.ResponseWriter, status int, body string) {
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

// Question is a tool call and its answer.
type Question struct {
	Tool string
	Args map[string]any
	// Want is the whole answer, or a part of it when the call must fail.
	Want  string
	Fails bool
}

// Check asks every question through call, which returns the text of the answer and whether it is a tool error.
func Check(t testkit.T, call func(tool string, args map[string]any) (string, bool)) {
	t.Helper()
	for _, q := range Questions {
		got, failed := call(q.Tool, q.Args)
		testkit.Equal(t, q.Tool+" is an error", failed, q.Fails)
		if q.Fails {
			testkit.Contains(t, got, q.Tool+": ", q.Want)
			continue
		}
		testkit.Equal(t, q.Tool, got, q.Want)
	}
}
