package mcpserver

// TODO(move:dendrite-mcp-hub,DMCP-1): the MCP JSON-RPC server and its tool registry are owned by dendrite-mcp-hub (Go).
//   When: the hub defines small ports per tool group and control injects its implementations (DMCP-1); tool files then move group by group with their tests. The hub never imports control.
//   Stays in Go: the implementations behind the ports (tracker, rag, devtool) and the wiring in cmd/dendrite/mcp.go.
//   Until then: fix bugs here, but do not add features; add them in the Rust repository.

import (
	"fmt"
	"os"
	"strings"

	hub "github.com/yasuomaidana/dendrite-mcp-hub/pkg/mcpserver"

	"Dendrite/pkg/mcpserver/upstreams"
)

// Profile selects how much of the control-plane tool surface an agent sees. Every tool listed
// costs context in every request, so day-to-day agent sessions use the core profile.
type Profile string

const (
	// ProfileCore exposes retrieval, the code graph, Plane ticket tools, the ticket lifecycle tools and Penpot reads only.
	ProfileCore Profile = "core"
	// ProfileFull exposes every registered tool.
	ProfileFull Profile = "full"
)

// ReaToolPrefix starts the name of every reverse-engineering (REA) tool.
const ReaToolPrefix = "dendrite_rea_"

// ProfileEnv names the environment variable that selects the profile when no flag is given.
const ProfileEnv = "DENDRITE_MCP_PROFILE"

// The core set was chosen from `dendrite inter probe` (2026-10-28): every read-only RAG, graph and
// Plane tool answered. The slow ones (Plane smart-select 28s, hitl_sync 50s, replicate 8s on a
// 360-issue board) are tracked in DEN-338 rather than dropped, because Plane is essential.
// Writers (issue_create, relation_link, push_status, doc_sync, replicate, ticket_set) are not
// probed; they are covered by their own tests. Everything outside core is still available with
// the full profile.
//
// CoreToolPrefixes and CoreToolNames are the control-plane tools in the core profile.
// The REA tools are in the core set because the dendrite-rea skill sends every agent (AGY above all) to them,
// and the server AGY registers runs the core profile. The penpot_* tools are there because a ticket links designs
// (dendrite_query_context) and an agent has to read further than the ticket shows.
// The tools of pkg/mcpserver/upstreams are not filtered: naming an upstream is asking for its tools.
//
// Synapse tools are served by the scoped synapse server (NewSynapseServer), which is always
// confined to the relationship and is not filtered.
var (
	CoreToolPrefixes = []string{"dendrite_rag_", "dendrite_graph_", "dendrite_plane_", "dendrite_ticket_", ReaToolPrefix, "penpot_"}
	CoreToolNames    = map[string]bool{"dendrite_query_context": true, "dendrite_synapse_peers": true, upstreams.StatusTool: true}
)

// ParseProfile validates a profile name; an empty name means defaultProfile.
func ParseProfile(name string, defaultProfile Profile) (Profile, error) {
	switch p := Profile(strings.ToLower(strings.TrimSpace(name))); p {
	case "":
		return defaultProfile, nil
	case ProfileCore, ProfileFull:
		return p, nil
	default:
		return "", fmt.Errorf("invalid MCP profile %q: use core or full", name)
	}
}

// ProfileFromEnv reads ProfileEnv, falling back to defaultProfile when unset.
func ProfileFromEnv(defaultProfile Profile) (Profile, error) {
	return ParseProfile(os.Getenv(ProfileEnv), defaultProfile)
}

// InProfile reports whether the named tool is exposed by the profile.
func (p Profile) InProfile(tool string) bool {
	if p != ProfileCore {
		return true
	}
	if CoreToolNames[tool] {
		return true
	}
	for _, prefix := range CoreToolPrefixes {
		if strings.HasPrefix(tool, prefix) {
			return true
		}
	}
	return false
}

// ApplyProfile returns a server holding only the tools of src that the profile exposes. The
// full profile returns src itself.
func ApplyProfile(src *Server, p Profile) *Server {
	if p != ProfileCore {
		return src
	}
	return hub.FilterTools(src, p.InProfile)
}
