//go:build penpotlive

package main

import (
	"os"
	"os/exec"
	"testing"

	"Dendrite/pkg/testkit"
	"Dendrite/pkg/ui/penpot/rpc"
)

// TestLivePenpot calls the eight penpot_* tools of the built binary, over stdio, for a running Penpot. It reads the
// designs "dendrite-scratch" and "dendrite-scratch-hub" and writes nothing:
//
//	PENPOT_ACCESS_TOKEN=... go test -count=1 -tags penpotlive -run TestLivePenpot ./cmd/dendrite
//
// PENPOT_BACKEND_URL names another Penpot than http://127.0.0.1:9001. Without the token or Penpot the test fails.
func TestLivePenpot(t *testing.T) {
	token := os.Getenv(rpc.TokenEnv)
	if token == "" {
		t.Fatalf("%s is not set: this test needs a running Penpot and an access token", rpc.TokenEnv)
	}
	binary := buildDendrite(t)
	checkPenpot(t, startHost(t, binary))

	verify := func(token string) (string, error) {
		cmd := exec.Command(binary, "motor", "start", "penpot", "--verify-mcp")
		cmd.Dir = t.TempDir() // no compose file, so nothing is started
		cmd.Env = append(os.Environ(), rpc.TokenEnv+"="+token)
		out, err := cmd.CombinedOutput()
		testkit.NotContains(t, string(out), token)
		return string(out), err
	}
	out, err := verify(token)
	testkit.Check(t, err)
	testkit.Contains(t, out, "The Penpot MCP tools read ")

	out, err = verify("wrong-token")
	testkit.Equal(t, "a wrong token fails", err != nil, true)
	testkit.Contains(t, out, "penpot refused the access token")
}
