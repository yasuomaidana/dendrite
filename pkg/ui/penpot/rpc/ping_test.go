package rpc

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"Dendrite/pkg/testkit"
)

func TestPingNeedsOnlyAnAnswer(t *testing.T) {
	status := http.StatusNotFound // what Penpot's backend says to GET /
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer srv.Close()
	t.Setenv(BaseURLEnv, srv.URL+"/")
	t.Setenv(TokenEnv, "")
	testkit.Check(t, Ping(t.Context()))
	for _, status = range []int{http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout} {
		if err := Ping(t.Context()); !errors.Is(err, ErrUnreachable) {
			t.Errorf("a proxy without a backend (%d): %v", status, err)
		}
	}
	srv.Close()
	if err := Ping(t.Context()); !errors.Is(err, ErrUnreachable) {
		t.Errorf("a stopped Penpot: %v", err)
	}
	t.Setenv(BaseURLEnv, "http://[bad")
	if err := Ping(t.Context()); err == nil {
		t.Error("a broken address was accepted")
	}
}

func TestBaseURLIsTheLocalBackendUnlessTheEnvironmentNamesOne(t *testing.T) {
	t.Setenv(BaseURLEnv, "")
	testkit.Equal(t, "default", BaseURL(), DefaultBaseURL)
	t.Setenv(BaseURLEnv, "https://penpot.example/")
	testkit.Equal(t, "from the environment", BaseURL(), "https://penpot.example")
}
