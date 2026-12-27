package mcpserver_test

import (
	"reflect"
	"testing"

	hub "github.com/yasuomaidana/dendrite-mcp-hub/pkg/mcpserver"

	. "Dendrite/pkg/mcpserver"
)

// The helpers that moved to dendrite-mcp-hub have one implementation: this package only re-exports it, so
// a fix in the hub reaches every Dendrite tool.
func TestTheMovedHelpersAreTheHubsOwn(t *testing.T) {
	for name, pair := range map[string][2]any{
		"AddTool":          {AddTool, hub.AddTool},
		"ContentText":      {ContentText, hub.ContentText},
		"ErrorResult":      {ErrorResult, hub.ErrorResult},
		"IndentJSON":       {IndentJSON, hub.IndentJSON},
		"JsonResult":       {JsonResult, hub.JsonResult},
		"ListProp":         {ListProp, hub.ListProp},
		"ObjectSchema":     {ObjectSchema, hub.ObjectSchema},
		"ProbeOne":         {ProbeOne, hub.ProbeOne},
		"ProbeTools":       {ProbeTools, hub.ProbeTools},
		"PropsSchema":      {PropsSchema, hub.PropsSchema},
		"ResultOrError":    {ResultOrError, hub.ResultOrError},
		"TextResult":       {TextResult, hub.TextResult},
		"TypedProp":        {TypedProp, hub.TypedProp},
		"WriteProbeMatrix": {WriteProbeMatrix, hub.WriteProbeMatrix},
	} {
		if reflect.ValueOf(pair[0]).Pointer() != reflect.ValueOf(pair[1]).Pointer() {
			t.Errorf("%s is a local copy, not the hub's", name)
		}
	}
	for name, pair := range map[string][2]any{
		"ProbeSpec":   {ProbeSpec{}, hub.ProbeSpec{}},
		"ProbeResult": {ProbeResult{}, hub.ProbeResult{}},
	} {
		if reflect.TypeOf(pair[0]) != reflect.TypeOf(pair[1]) {
			t.Errorf("%s is a local copy, not the hub's", name)
		}
	}
}
