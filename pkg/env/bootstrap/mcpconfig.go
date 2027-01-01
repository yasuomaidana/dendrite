package bootstrap

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"
	"github.com/yasuomaidana/dendrite-mcp-hub/pkg/jetbrains"

	"Dendrite/pkg/env/bootstrap/skills"
	"Dendrite/pkg/synapseide"
)

// mcpConfigPaths are the MCP configuration files of the agent families, relative to the repository root:
// Claude Code, Antigravity (AGY) JetBrains and Codex. All four get the same servers.
var mcpConfigPaths = []string{".mcp.json", ".agents/mcp.json", ".ai/mcp/mcp.json", codexConfig}

type mcpServer struct {
	name  string
	entry jetbrains.MCPServerEntry
}

// mcpServersFor lists the servers an agent in the repository at root should have: dendrite itself with the
// core profile (retrieval, the code graph, Plane and the ticket lifecycle tools), and one scoped server per
// synapse the repository belongs to. The command is "dendrite" on PATH, so the committed file works on any machine.
func mcpServersFor(root string) []mcpServer {
	servers := []mcpServer{{
		name:  "dendrite",
		entry: jetbrains.MCPServerEntry{Command: "dendrite", Args: []string{"inter", "serve", "--profile", "core"}},
	}}
	for _, g := range peerGroupsOf(root) {
		servers = append(servers, mcpServer{
			name:  synapseide.SynapseServerName(g.Synapse),
			entry: jetbrains.MCPServerEntry{Command: "dendrite", Args: []string{"inter", "serve", "--synapse", g.Synapse}},
		})
	}
	return servers
}

// writeMCPConfigs adds the servers to every MCP config file, keeping the other servers and keys. A file that
// cannot be parsed is left alone and reported; the others are still written.
func writeMCPConfigs(root string, dryRun bool) (created, updated []string, err error) {
	if dryRun {
		return nil, nil, nil
	}
	servers := mcpServersFor(root)
	var errs []error
	for _, rel := range mcpConfigPaths {
		path := filepath.Join(root, filepath.FromSlash(rel))
		before, readErr := os.ReadFile(path)
		existed := readErr == nil
		var failed error
		if rel == codexConfig {
			if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
				failed = readErr
			} else {
				failed = addCodexServers(path, before, servers)
			}
		} else {
			for _, s := range servers {
				if _, upsertErr := jetbrains.UpsertMCPServer(path, s.name, s.entry); upsertErr != nil {
					failed = upsertErr
					break
				}
			}
		}
		if failed != nil {
			errs = append(errs, fmt.Errorf("%s: %w", rel, failed))
			continue
		}
		after, _ := os.ReadFile(path)
		switch {
		case !existed:
			created = append(created, rel)
		case !bytes.Equal(before, after):
			updated = append(updated, rel)
		}
	}
	return created, updated, errors.Join(errs...)
}

// MissingAgentFiles lists what `dendrite soma prepare` would write so that every agent can work with designs, and
// is not there: the MCP configurations that name the dendrite server, and the design skill.
func MissingAgentFiles(root string) []string {
	var missing []string
	for _, rel := range mcpConfigPaths {
		var config struct {
			Servers map[string]any `json:"mcpServers"`
		}
		data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if rel == codexConfig {
			var cfg codexSettings
			if toml.Unmarshal(data, &cfg) != nil || cfg.Servers["dendrite"] == nil {
				missing = append(missing, rel)
			}
			continue
		}
		_ = json.Unmarshal(data, &config) // a file that cannot be read names no server
		if config.Servers["dendrite"] == nil {
			missing = append(missing, rel)
		}
	}
	for _, dir := range skillDirs {
		rel := dir + "/" + skills.Design + "/SKILL.md"
		if !fileExists(filepath.Join(root, filepath.FromSlash(rel))) {
			missing = append(missing, rel)
		}
	}
	return missing
}
