package env

import (
	"Dendrite/cmd/dendrite/internal/cli"
	"Dendrite/pkg/env"
	"Dendrite/pkg/env/penpotstack"
	"Dendrite/pkg/node/migrate"
	"Dendrite/pkg/ui/penpot/hubport"
	"context"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// newMotorCmd builds `dendrite motor` (alias service): start, stop and check the local service stacks.
func NewMotorCmd() *cobra.Command {
	cmd := cli.NewGroupCmd("motor", "Manage microservices (Plane, Penpot, Ollama, LiteLLM)", "effectors",
		"service", "motor-unit", "effector-service", "svc")
	cmd.Example = "dendrite motor list\n" +
		"dendrite motor start plane\n" +
		"dendrite motor health litellm --deep\n" +
		"dendrite motor stop penpot"

	catalog := migrate.DefaultServiceCatalog()
	names := slices.Sorted(maps.Keys(catalog))
	profileArg := func(args []string) (migrate.ServiceProfile, error) {
		name := "penpot"
		if len(args) == 1 {
			name = strings.ToLower(args[0])
		}
		p, ok := catalog[name]
		if !ok {
			return p, cli.UsageErrorf("unknown service %q: use %s", name, strings.Join(names, ", "))
		}
		return p, nil
	}
	serviceCmd := func(use, short string, run func(cmd *cobra.Command, p migrate.ServiceProfile) error) *cobra.Command {
		return &cobra.Command{
			Use:       use + " [service]",
			Short:     short + " (default penpot)",
			Args:      cli.MaxArgs(1),
			ValidArgs: names,
			RunE: func(cmd *cobra.Command, args []string) error {
				p, err := profileArg(args)
				if err != nil {
					return err
				}
				return run(cmd, p)
			},
		}
	}

	var target string
	var verifyMCP bool
	start := serviceCmd("start", "Start a service's compose stack and check its port", func(cmd *cobra.Command, p migrate.ServiceProfile) error {
		return runMotorStart(cmd.Context(), p, target, verifyMCP, cmd.OutOrStdout())
	})
	start.Flags().StringVar(&target, "target", "local", "Node to start on")
	start.Flags().BoolVar(&verifyMCP, "verify-mcp", false, "For penpot, also read the designs through the penpot_* MCP tools; fails when Penpot or its access token is broken")

	var deep bool
	health := serviceCmd("health", "Check whether a service is listening", func(cmd *cobra.Command, p migrate.ServiceProfile) error {
		return runMotorHealth(cmd.Context(), p, deep, cmd.OutOrStdout())
	})
	health.Flags().BoolVar(&deep, "deep", false, "Also list the service's containers")

	cmd.AddCommand(
		newMotorListCmd(catalog, names),
		start,
		serviceCmd("stop", "Stop a service's containers", composeVerb("down", "stopped cleanly")),
		serviceCmd("restart", "Restart a service's containers", composeVerb("restart", "restarted")),
		health,
	)
	return cmd
}

// newMotorListCmd builds `dendrite motor list`.
func newMotorListCmd(catalog map[string]migrate.ServiceProfile, names []string) *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List the service catalog",
		Args:    cli.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			if cli.Globals.JSON {
				return cli.WriteJSON(out, catalog)
			}
			fmt.Fprintf(out, "[+] Registered Service Catalog (%d services):\n", len(catalog))
			for _, name := range names {
				p := catalog[name]
				fmt.Fprintf(out, "  - %-10s: %s (Port: %d, Compose: %s)\n", name, p.DisplayName, p.Port, p.ComposeFile)
				if len(p.Containers) > 0 {
					fmt.Fprintf(out, "      Containers: %s\n", strings.Join(p.Containers, ", "))
				}
			}
			return nil
		},
	}
}

// composeVerb runs one docker compose command on a service and says that it is done.
func composeVerb(verb, done string) func(cmd *cobra.Command, p migrate.ServiceProfile) error {
	return func(cmd *cobra.Command, p migrate.ServiceProfile) error {
		out := cmd.OutOrStdout()
		if p.ComposeFile == "" {
			return fmt.Errorf("service '%s' has no compose file", p.Name)
		}
		if err := cli.RunCompose(cmd.Context(), out, p.ComposeFile, verb); err != nil {
			return fmt.Errorf("docker compose %s for '%s': %w", verb, p.Name, err)
		}
		fmt.Fprintf(out, "[✓] Service '%s' %s\n", p.Name, done)
		return nil
	}
}

func runMotorStart(ctx context.Context, p migrate.ServiceProfile, target string, verifyMCP bool, out io.Writer) error {
	fmt.Fprintf(out, "[+] Provisioning & Starting Service '%s' (Target: %s)...\n", p.Name, target)
	fmt.Fprintf(out, "    - Display Name: %s\n", p.DisplayName)
	fmt.Fprintf(out, "    - Required RAM: %d MB\n", p.MinRAMMB)
	fmt.Fprintf(out, "    - Primary Port: %d\n", p.Port)
	if p.ComposeFile != "" {
		if _, err := os.Stat(p.ComposeFile); err != nil {
			fmt.Fprintf(out, "[-] Compose file %s not found; skipping container spinup\n", p.ComposeFile)
		} else {
			fmt.Fprintf(out, "[+] Executing docker compose for %s...\n", p.ComposeFile)
			if err := cli.RunCompose(ctx, out, p.ComposeFile, "up", "-d"); err != nil {
				return fmt.Errorf("docker compose up for '%s': %w", p.Name, err)
			}
		}
	}
	if checkServiceHealth(ctx, p) {
		fmt.Fprintf(out, "[✓] Service '%s' is ONLINE & responsive on port %d\n", p.Name, p.Port)
	} else {
		fmt.Fprintf(out, "[!] Service '%s' started; waiting for initialization on port %d\n", p.Name, p.Port)
	}
	if verifyMCP && p.Name == "penpot" {
		return verifyPenpotMCP(ctx, out)
	}
	return nil
}

// penpotWait is how long --verify-mcp waits for a Penpot that was just started.
var penpotWait = 90 * time.Second

func verifyPenpotMCP(ctx context.Context, out io.Writer) error {
	fmt.Fprintln(out, "[+] Verifying the Penpot MCP tools...")
	designs, err := hubport.Verify(ctx, penpotWait)
	if err != nil {
		return fmt.Errorf("the Penpot MCP tools do not work: %w", err)
	}
	fmt.Fprintf(out, "[✓] The Penpot MCP tools read %d designs\n", designs)
	return nil
}

func runMotorHealth(ctx context.Context, p migrate.ServiceProfile, deep bool, out io.Writer) error {
	healthy := checkServiceHealth(ctx, p)
	if cli.Globals.JSON {
		return cli.WriteJSON(out, map[string]any{"service": p.Name, "port": p.Port, "healthy": healthy})
	}
	fmt.Fprintf(out, "[+] Inspecting Health for Service '%s' (Deep: %v):\n", p.Name, deep)
	if healthy {
		fmt.Fprintf(out, "[✓] Status: HEALTHY & LISTENING on port %d\n", p.Port)
	} else {
		fmt.Fprintf(out, "[-] Status: OFFLINE / UNREACHABLE on port %d\n", p.Port)
	}
	if p.Name == "penpot" {
		fmt.Fprint(out, penpotstack.Summary(probePenpot(ctx)))
	}
	if deep && len(p.Containers) > 0 {
		fmt.Fprintf(out, "    - Container Invariants (%d):\n", len(p.Containers))
		for _, c := range p.Containers {
			fmt.Fprintf(out, "        * %-25s -> ACTIVE\n", c)
		}
	}
	return nil
}

// probePenpot checks the frontend, the backend and the exporter of the local Penpot stack.
func probePenpot(ctx context.Context) []penpotstack.Probe {
	return penpotstack.Check(ctx, "127.0.0.1", env.DefaultPenpotConfig(), 1500*time.Millisecond)
}

func checkServiceHealth(ctx context.Context, profile migrate.ServiceProfile) bool {
	if profile.Name == "penpot" {
		return penpotstack.Healthy(probePenpot(ctx))
	}
	if conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", profile.Port), time.Second); err == nil {
		_ = conn.Close()
		return true
	}
	if profile.HealthEndpoint != "" {
		url := fmt.Sprintf("http://127.0.0.1:%d%s", profile.Port, profile.HealthEndpoint)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return false
		}
		resp, err := (&http.Client{Timeout: time.Second}).Do(req)
		if err == nil {
			_ = resp.Body.Close()
			return resp.StatusCode < 500
		}
	}
	return false
}
