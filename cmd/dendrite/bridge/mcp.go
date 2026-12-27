package bridge

import (
	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/pkg/mcpserver"
	"Dendrite/pkg/mcpserver/catalog"
	"Dendrite/pkg/mcpserver/upstreams"
	"Dendrite/pkg/ollama"
	"Dendrite/pkg/synapse"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/yasuomaidana/dendrite-mcp-hub/pkg/upstream"
)

// buildMCPServer constructs the live Dendrite Control Plane MCP server with registered default tools.
func BuildMCPServer(profile mcpserver.Profile) *mcpserver.Server {
	srv := mcpserver.NewServer(mcpserver.ServerConfig{
		Name:    "Dendrite Control Plane MCP Server",
		Version: cli.Version,
	})
	catalog.RegisterDefaultTools(srv, mcpserver.Dependencies{
		DevStatus: "DEV_STATUS.md",
		OllamaURL: ollama.DefaultBaseURL,
	})
	return mcpserver.ApplyProfile(srv, profile)
}

// buildSynapseMCPServer constructs a scoped MCP server exposing only the synapse_* tools of one synapse.
func buildSynapseMCPServer(id string) (*mcpserver.Server, error) {
	st, err := synapse.DefaultStore()
	if err != nil {
		return nil, err
	}
	return mcpserver.NewSynapseServer(mcpserver.SynapseScope{Store: st, ID: id}, cli.Version)
}

// interServer is what the flags of `dendrite inter` ask for.
type interServer struct {
	synapseID, profile string
	upstreams          []string
}

// build makes the server and lists its upstreams, which are not connected yet. A synapse server has none.
func (o interServer) build() (*mcpserver.Server, []upstream.Entry, error) {
	if o.synapseID != "" {
		if len(o.upstreams) > 0 {
			return nil, nil, cli.UsageErrorf("--upstream cannot be used with --synapse: that server has only the tools of the synapse")
		}
		srv, err := buildSynapseMCPServer(o.synapseID)
		return srv, nil, err
	}
	profile, err := mcpserver.ParseProfile(o.profile, mcpserver.ProfileCore)
	if o.profile == "" {
		profile, err = mcpserver.ProfileFromEnv(mcpserver.ProfileCore)
	}
	if err != nil {
		return nil, nil, cli.UsageErrorf("%v", err)
	}
	names := o.upstreams
	if len(names) == 0 {
		names = strings.Split(os.Getenv(upstreams.Env), ",")
	}
	entries, err := upstreams.Entries(names...)
	if err != nil {
		return nil, nil, cli.UsageErrorf("%v", err)
	}
	return BuildMCPServer(profile), entries, nil
}

// connected runs fn with the server and its upstreams, and stops the servers it started.
func (o interServer) connected(ctx context.Context, fn func(ctx context.Context, srv *mcpserver.Server) error) error {
	srv, entries, err := o.build()
	if err != nil {
		return err
	}
	if entries == nil {
		return fn(ctx, srv)
	}
	ctx, stop := untilStopped(ctx)
	defer stop()
	links := upstreams.Connect(ctx, srv, entries)
	done := make(chan error, 1)
	go func() { done <- fn(ctx, srv) }()
	select {
	case err = <-done:
	case <-ctx.Done(): // a tool that does not look at its context is not waited for
		err = ctx.Err()
	}
	return errors.Join(err, links.Close())
}

func (o interServer) serve(ctx context.Context, in io.Reader, out io.Writer) error {
	srv, entries, err := o.build()
	if err != nil {
		return err
	}
	if entries == nil {
		err = srv.ServeStdio(ctx, in, out)
	} else {
		ctx, stop := untilStopped(ctx)
		defer stop()
		err = upstreams.Serve(ctx, srv, in, out, entries)
	}
	if err != nil && err != io.EOF && !errors.Is(err, context.Canceled) {
		return fmt.Errorf("MCP server terminated: %w", err)
	}
	return nil
}

// untilStopped ends the context on Ctrl-C, when the process is asked to stop and when its terminal is closed. The
// upstream servers run in process groups of their own, so no such signal reaches them: dendrite has to stop them.
func untilStopped(ctx context.Context) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
}

// NewInterCmd builds `dendrite inter` (alias mcp): the Model Context Protocol server over stdio.
func NewInterCmd() *cobra.Command {
	cmd := cli.NewGroupCmd("inter", "Model Context Protocol (MCP) server over stdio", "cleft", "mcp", "interneuron-mcp")
	cmd.Example = "dendrite inter serve\n" +
		"dendrite inter serve --synapse web-api\n" +
		"dendrite inter serve --upstream playwright\n" +
		"dendrite inter tools\n" +
		"dendrite inter call dendrite_ticket_smart_select '{}'"
	var o interServer
	cmd.PersistentFlags().StringVar(&o.synapseID, "synapse", "", "Expose only the synapse_* tools of this synapse")
	cmd.PersistentFlags().StringVar(&o.profile, "profile", "", "Tool profile: core (RAG, graph, Plane, Penpot reads: the probed, working set) or full (every tool); env "+mcpserver.ProfileEnv+", default core")
	cmd.PersistentFlags().StringSliceVar(&o.upstreams, "upstream", nil, "Also connect to these MCP servers and list their tools: "+strings.Join(upstreams.Names(), ", ")+"; env "+upstreams.Env+", default none")

	serve := &cobra.Command{
		Use:     "serve",
		Aliases: []string{"stdio"},
		Short:   "Serve MCP over stdin/stdout",
		Args:    cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return o.serve(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
	tools := &cobra.Command{
		Use:     "tools",
		Aliases: []string{"list", "ls"},
		Short:   "List the registered MCP tools",
		Args:    cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return o.connected(cmd.Context(), func(_ context.Context, srv *mcpserver.Server) error {
				return runInterTools(srv, cmd.OutOrStdout())
			})
		},
	}
	call := &cobra.Command{
		Use:   "call <tool> [arguments-json]",
		Short: "Call one MCP tool and print its result",
		Args:  cli.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			callArgs := map[string]any{}
			if len(args) > 1 {
				if err := json.Unmarshal([]byte(args[1]), &callArgs); err != nil {
					return cli.UsageErrorf("arguments must be a JSON object: %v", err)
				}
			}
			return o.connected(cmd.Context(), func(ctx context.Context, srv *mcpserver.Server) error {
				return runInterCall(ctx, srv, args[0], callArgs, cmd.OutOrStdout())
			})
		},
	}
	var probeTimeout time.Duration
	probe := &cobra.Command{
		Use:   "probe",
		Short: "Call every read-only MCP tool once and print a pass/fail matrix",
		Long: "probe calls only tools that read (never create, update or delete anything) and reports PASS, FAIL or SKIP\n" +
			"for each. Plane, Ollama and the RAG sidecar must be running for their tools to pass; a FAIL names the\n" +
			"reason. Run it against the profile you ship: tools outside the profile are SKIP.",
		Args: cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			specs := mcpserver.DefaultProbeSpecs()
			if probeTimeout > 0 {
				for i := range specs {
					specs[i].Timeout = probeTimeout
				}
			}
			return o.connected(cmd.Context(), func(ctx context.Context, srv *mcpserver.Server) error {
				results := mcpserver.ProbeTools(ctx, srv, specs)
				if fails := mcpserver.WriteProbeMatrix(cmd.OutOrStdout(), results); fails > 0 {
					return fmt.Errorf("%d of %d probed MCP tools failed", fails, len(results))
				}
				return nil
			})
		},
	}
	probe.Flags().DurationVar(&probeTimeout, "timeout", 0, "Override every probe's timeout (default: per tool, 5s unless it needs more)")
	cmd.AddCommand(serve, tools, call, probe)
	return cmd
}

func runInterTools(srv *mcpserver.Server, out io.Writer) error {
	tools := srv.ListTools()
	if cli.Globals.JSON {
		return cli.WriteJSON(out, tools)
	}
	fmt.Fprintf(out, "[+] Registered Dendrite MCP Tools (%d):\n", len(tools))
	for _, t := range tools {
		fmt.Fprintf(out, "    - %-25s: %s\n", t.Name, t.Description)
	}
	return nil
}

func runInterCall(ctx context.Context, srv *mcpserver.Server, tool string, callArgs map[string]any, out io.Writer) error {
	rawParams, err := json.Marshal(mcpserver.CallToolParams{Name: tool, Arguments: callArgs})
	if err != nil {
		return err
	}
	reqBytes, err := json.Marshal(mcpserver.JSONRPCRequest{JSONRPC: "2.0", ID: 1, Method: "tools/call", Params: rawParams})
	if err != nil {
		return err
	}
	resp := srv.HandleRequest(ctx, reqBytes)
	if resp == nil {
		return fmt.Errorf("no response from MCP server")
	}
	if resp.Error != nil {
		return fmt.Errorf("MCP error (%d): %s", resp.Error.Code, resp.Error.Message)
	}
	return cli.WriteJSON(out, resp.Result)
}
