package cortex

import (
	"Dendrite/cmd/dendrite/cortex/design"
	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/pkg/server"
	"Dendrite/pkg/ui/penpot"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
)

const DefaultPenpotEndpoint = "http://localhost:9000"

// newCortexCmd builds `dendrite cortex` (alias ui): the web cockpit, Penpot sync and the creative canvas.
func NewCortexCmd() *cobra.Command {
	cmd := cli.NewGroupCmd("cortex", "Embedded Web Control Cockpit and telemetry server", "cortex",
		"ui", "cortex-cockpit")
	cmd.Example = "dendrite cortex serve --port 3456\n" +
		"dendrite cortex sync --file web/src/Button.svelte --ticket DEN-810\n" +
		"dendrite cortex canvas dispatch --action WRITE_PLAN --prompt \"Q4 roadmap\"\n" +
		"dendrite cortex design doctor"
	cmd.AddCommand(newCortexServeCmd(), newCortexSyncCmd(), newCortexCanvasCmd(), design.NewCmd())
	return cmd
}

func newCortexServeCmd() *cobra.Command {
	var port int
	var noAuth bool
	cmd := &cobra.Command{
		Use:     "serve",
		Aliases: []string{"start"},
		Short:   "Run the web cockpit and telemetry server in the foreground (Ctrl+C stops it)",
		Args:    cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return runCortexServe(ctx, port, noAuth, cmd.OutOrStdout())
		},
	}
	cmd.Flags().IntVar(&port, "port", 3456, "Listen port")
	cmd.Flags().BoolVar(&noAuth, "no-auth", false, "Serve without an access token (any local process can then call the API)")
	return cmd
}

func runCortexServe(ctx context.Context, port int, noAuth bool, out io.Writer) error {
	reg, _ := cli.NewProjectRegistry()
	cfg := server.ServerConfig{Host: "127.0.0.1", Port: port, Version: cli.Version}
	if !noAuth {
		token, err := server.GenerateToken()
		if err != nil {
			return fmt.Errorf("generate access token: %w", err)
		}
		cfg.AuthToken = token
	}
	srv := server.NewServer(cfg, reg, server.NewTelemetryHub())
	start := time.Now()
	if err := srv.Start(); err != nil {
		return fmt.Errorf("start Dendrite Web UI: %w", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()
	query := ""
	if cfg.AuthToken != "" {
		query = "/?token=" + cfg.AuthToken
	}
	fmt.Fprintf(out, "[✓] Dendrite Web UI listening at http://127.0.0.1:%d%s (Started in %v)\n", port, query, time.Since(start))
	if cfg.AuthToken != "" {
		fmt.Fprintln(out, "    - Access token required: open the URL above once, or send 'Authorization: Bearer <token>'.")
	} else {
		fmt.Fprintln(out, "[!] --no-auth: the API accepts any local request; only Host and Origin are checked.")
	}
	fmt.Fprintf(out, "    - WebSocket Telemetry: ws://127.0.0.1:%d/api/v1/telemetry/ws\n", port)
	fmt.Fprintf(out, "    - REST API Snapshot:   http://127.0.0.1:%d/api/v1/telemetry/snapshot\n", port)
	fmt.Fprintf(out, "    - Prometheus Metrics:  http://127.0.0.1:%d/metrics\n", port)
	fmt.Fprintln(out, "[+] Press Ctrl+C to stop.")
	<-ctx.Done()
	return nil
}

func newCortexSyncCmd() *cobra.Command {
	opts := penpot.SyncOptions{TicketID: "DEN-810", PenpotEndpoint: DefaultPenpotEndpoint, CommentPlane: true}
	cmd := &cobra.Command{
		Use:     "sync",
		Aliases: []string{"penpot"},
		Short:   "Extract a UI component's tokens and props and sync them to Penpot and the Plane ticket",
		Args:    cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCortexSync(cmd.Context(), opts, cmd.OutOrStdout())
		},
	}
	cli.AddFileFlag(cmd, &opts.FilePath, "", "UI component file")
	cli.AddTicketFlag(cmd, &opts.TicketID, opts.TicketID)
	cmd.Flags().StringVarP(&opts.PenpotEndpoint, "endpoint", "e", opts.PenpotEndpoint, "Penpot URL")
	cli.AddDryRunFlag(cmd, &opts.DryRun)
	cli.RequireFlags(cmd, "file")
	return cmd
}

func runCortexSync(ctx context.Context, opts penpot.SyncOptions, out io.Writer) error {
	res, err := penpot.NewSynchronizer(nil).Sync(ctx, opts)
	if err != nil {
		return fmt.Errorf("UI synchronization: %w", err)
	}
	if cli.Globals.JSON {
		return cli.WriteJSON(out, res)
	}
	fmt.Fprintf(out, "[✓] Successfully synchronized UI component '%s' (%s) with Penpot & Plane\n", res.Component.Name, res.Component.Framework)
	fmt.Fprintf(out, "    * Design Tokens:   %d tokens extracted\n", len(res.Component.Tokens))
	fmt.Fprintf(out, "    * Component Props: %s\n", strings.Join(res.Component.Props, ", "))
	fmt.Fprintf(out, "    * Penpot Frame:    %s\n", res.PenpotFrameURL)
	fmt.Fprintf(out, "    * Plane Synced:    %v (Ticket: %s)\n", res.PlaneSynced, res.TicketID)
	fmt.Fprintf(out, "    * Service Status:  %s\n", res.Notes)
	return nil
}
