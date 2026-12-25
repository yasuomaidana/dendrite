package mcpserver

import hub "github.com/yasuomaidana/dendrite-mcp-hub/pkg/mcpserver"

// The MCP protocol server, its wire types and the tool registry live in
// dendrite-mcp-hub; this package registers Dendrite's control-plane tools into it.
type (
	Server              = hub.Server
	ServerConfig        = hub.ServerConfig
	ServerInfo          = hub.ServerInfo
	Tool                = hub.Tool
	ToolHandler         = hub.ToolHandler
	CallToolParams      = hub.CallToolParams
	CallToolResult      = hub.CallToolResult
	ContentItem         = hub.ContentItem
	ListToolsResult     = hub.ListToolsResult
	InitializeResult    = hub.InitializeResult
	JSONRPCRequest      = hub.JSONRPCRequest
	JSONRPCResponse     = hub.JSONRPCResponse
	JSONRPCError        = hub.JSONRPCError
	ServerCapabilities  = hub.ServerCapabilities
	ToolsCapability     = hub.ToolsCapability
	ResourcesCapability = hub.ResourcesCapability
	PromptsCapability   = hub.PromptsCapability
	ProbeSpec           = hub.ProbeSpec
	ProbeResult         = hub.ProbeResult
)

// Protocol constants re-exported from dendrite-mcp-hub.
const (
	ProtocolVersion       = hub.ProtocolVersion
	JSONRPCVersion        = hub.JSONRPCVersion
	ErrCodeParseError     = hub.ErrCodeParseError
	ErrCodeInvalidRequest = hub.ErrCodeInvalidRequest
	ErrCodeMethodNotFound = hub.ErrCodeMethodNotFound
	ErrCodeInvalidParams  = hub.ErrCodeInvalidParams
	ErrCodeInternalError  = hub.ErrCodeInternalError
)

// DefaultProbeTimeout bounds every probe that does not set its own.
const DefaultProbeTimeout = hub.DefaultProbeTimeout

// Errors re-exported from dendrite-mcp-hub.
var (
	ErrServerClosed       = hub.ErrServerClosed
	ErrToolNotFound       = hub.ErrToolNotFound
	ErrInvalidRequestType = hub.ErrInvalidRequestType
)

// Helpers re-exported from dendrite-mcp-hub, so the tool packages need one import: tool results, JSON
// schemas, registration and the probe runner. Fix or extend them in the hub.
var (
	TextResult    = hub.TextResult
	JsonResult    = hub.JsonResult
	ErrorResult   = hub.ErrorResult
	ResultOrError = hub.ResultOrError
	IndentJSON    = hub.IndentJSON
	ContentText   = hub.ContentText

	TypedProp    = hub.TypedProp
	ListProp     = hub.ListProp
	PropsSchema  = hub.PropsSchema
	ObjectSchema = hub.ObjectSchema
	AddTool      = hub.AddTool

	ProbeTools       = hub.ProbeTools
	ProbeOne         = hub.ProbeOne
	WriteProbeMatrix = hub.WriteProbeMatrix
)

// Dendrite's identity for the control-plane MCP server.
const (
	defaultName    = "Dendrite Control Plane MCP Server"
	defaultVersion = "0.1.0"
)

// NewServer creates a hub MCP server branded as the Dendrite control plane when cfg
// leaves the name or version empty.
func NewServer(cfg ServerConfig) *Server {
	if cfg.Name == "" {
		cfg.Name = defaultName
	}
	if cfg.Version == "" {
		cfg.Version = defaultVersion
	}
	return hub.NewServer(cfg)
}
