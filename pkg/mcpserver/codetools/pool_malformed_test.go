package codetools_test

import (
	"os"
	"path/filepath"
	"testing"

	"Dendrite/pkg/mcpserver/codetools"
	"Dendrite/pkg/mcpserver/mcptest"
	"Dendrite/pkg/testkit"
)

// usePool points the pool tools at a config file with the given content.
func usePool(t *testing.T, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "pool.json")
	testkit.WriteFile(t, file, content, 0o644)
	old := codetools.PoolConfigFile
	codetools.PoolConfigFile = file
	t.Cleanup(func() { codetools.PoolConfigFile = old })
	return file
}

func TestPoolToolsReportAMalformedConfigAndKeepIt(t *testing.T) {
	const broken = `{"projects":[{"name":"kept","path":"/kept"},]}`
	file := usePool(t, broken)
	srv := mcptest.ToolsWith(t, nil, "")
	for tool, args := range map[string]string{
		"dendrite_pool_add":     `{"directories":["` + goProject(t, "example.com/new") + `"]}`,
		"dendrite_pool_list":    `{}`,
		"dendrite_pool_resolve": `{}`,
	} {
		text, isErr := mcptest.CallTool(t, srv, tool, args)
		if !isErr {
			t.Errorf("%s = %q, want a tool error", tool, text)
		}
		testkit.Contains(t, text, file, "invalid character")
	}
	got := string(testkit.Build(t, func() ([]byte, error) { return os.ReadFile(file) }))
	testkit.Equal(t, "pool.json", got, broken)
}

// The server used to read the config once, when the package was loaded: a later add wrote that old state back.
func TestPoolAddKeepsAnEntryWrittenAfterTheServerStarted(t *testing.T) {
	file := usePool(t, `{"projects":[]}`)
	srv := mcptest.ToolsWith(t, nil, "")
	testkit.WriteFile(t, file, `{"projects":[{"name":"other","path":"/other"}]}`, 0o644)
	if text, isErr := mcptest.CallTool(t, srv, "dendrite_pool_add", `{"directories":["`+goProject(t, "example.com/new")+`"]}`); isErr {
		t.Fatal(text)
	}
	text, _ := mcptest.CallTool(t, srv, "dendrite_pool_list", `{}`)
	testkit.Contains(t, text, `"other"`, `example.com/new`)
}
