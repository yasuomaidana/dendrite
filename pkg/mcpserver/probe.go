package mcpserver

import (
	"os"
	"strings"
	"time"

	"Dendrite/pkg/mcpserver/upstreams"
	"Dendrite/pkg/ui/penpot/rpc"
)

// DefaultProbeSpecs are the tools that only read: they never create, update or delete tickets,
// files, indexes, services or remote state. Tools that write or reconfigure (for example
// dendrite_plane_issue_create, dendrite_plane_push_status, dendrite_plane_doc_sync,
// dendrite_ticket_update, dendrite_store_rm, dendrite_service_move, dendrite_ui_penpot_sync)
// are deliberately absent and must be judged from their own tests, never by calling them.
// Penpot is optional: it is probed only where an access token is configured, and then it has to answer.
func DefaultProbeSpecs() []ProbeSpec {
	specs := []ProbeSpec{
		{Tool: "dendrite_rag_retrieve", Args: map[string]any{"query": "register mcp tools", "detail": "map"}, Timeout: 15 * time.Second},
		{Tool: "dendrite_rag_ask", Args: map[string]any{"question": "what does RegisterDefaultTools do?"}, Timeout: 120 * time.Second},
		{Tool: "dendrite_graph_communities", Args: map[string]any{"limit": 3}, Timeout: 30 * time.Second},
		{Tool: "dendrite_graph_god_nodes", Args: map[string]any{"limit": 3}, Timeout: 30 * time.Second},
		{Tool: "dendrite_graph_explain", Args: map[string]any{"target": "RegisterDefaultTools"}, Timeout: 30 * time.Second},
		{Tool: "dendrite_graph_path", Args: map[string]any{"from": "RegisterDefaultTools", "to": "registerRAGTools"}, Timeout: 30 * time.Second},
		{Tool: "dendrite_plane_issues"},
		{Tool: "dendrite_plane_ticket_smart_select", Timeout: 20 * time.Second},
		{Tool: "dendrite_plane_replicate", Args: map[string]any{"dry_run": true}, Timeout: 20 * time.Second},
		{Tool: "dendrite_ticket_smart_select", Timeout: 20 * time.Second},
		{Tool: "dendrite_ticket_list"},
		{Tool: "dendrite_hitl_sync", Args: map[string]any{"dry_run": true}, Timeout: 30 * time.Second},
		{Tool: "dendrite_pool_list"},
		{Tool: "dendrite_ref_list"},
		{Tool: "dendrite_dist_sources"},
		{Tool: "dendrite_env_status"},
		{Tool: "dendrite_inference_list"},
		{Tool: "dendrite_inference_models"},
		{Tool: "dendrite_store_status"},
		{Tool: "dendrite_tokens_status"},
		{Tool: "dendrite_analyze_status"},
		{Tool: "dendrite_telemetry"},
		{Tool: upstreams.StatusTool},
	}
	if strings.TrimSpace(os.Getenv(rpc.TokenEnv)) != "" {
		specs = append(specs, ProbeSpec{Tool: "penpot_files", Args: map[string]any{"query": "dendrite"}, Timeout: 25 * time.Second})
	}
	return specs
}
