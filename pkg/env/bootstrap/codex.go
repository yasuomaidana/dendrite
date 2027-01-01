package bootstrap

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"
)

const codexConfig = ".codex/config.toml"

type codexSettings struct {
	Servers map[string]map[string]any `toml:"mcp_servers"`
}

// Append only missing tables so comments, local overrides and disabled servers survive prepare.
func addCodexServers(path string, before []byte, servers []mcpServer) error {
	var cfg codexSettings
	if err := toml.Unmarshal(before, &cfg); err != nil {
		return err
	}
	out := before
	for _, s := range servers {
		if cfg.Servers[s.name] != nil {
			continue
		}
		entry := map[string]any{"command": s.entry.Command, "args": s.entry.Args}
		body, err := toml.Marshal(entry)
		if err != nil {
			return err
		}
		out = fmt.Appendf(out, "\n[mcp_servers.%q]\n%s", s.name, body)
	}
	if len(out) == len(before) {
		return nil
	}
	if err := toml.Unmarshal(out, &cfg); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, out, 0600)
}
