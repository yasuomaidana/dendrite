//go:build penpotlive

package design

import (
	"context"
	"os"
	"reflect"
	"testing"

	"Dendrite/pkg/ui/penpot/rpc"
)

// TestLiveFile reads the dendrite-scratch file from a running Penpot and compares it with the captured
// answer in ../penpottest/testdata. It only reads. Run it with PENPOT_ACCESS_TOKEN set:
//
//	go test -tags penpotlive -run TestLiveFile ./pkg/ui/penpot/design
//
// PENPOT_LIVE_FILE names another file; that one only has to parse.
func TestLiveFile(t *testing.T) {
	client, err := rpc.NewFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	id := os.Getenv("PENPOT_LIVE_FILE")
	if id == "" {
		id = liveFile
	}
	got, err := Read(context.Background(), client, id)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s r%d: %d tokens, %d components, %d boards", got.Name, got.Revn, len(got.Tokens), len(got.Components), len(got.Frames))
	if id == liveFile && !reflect.DeepEqual(got, parsed(t, string(liveJSON(t)))) {
		t.Errorf("the live file differs from the captured one: %+v", got)
	}
}
