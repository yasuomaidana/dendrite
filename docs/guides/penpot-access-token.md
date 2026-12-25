# Penpot access token and exporter

Penpot runs from `stacks/compose.penpot.yaml` (`dendrite motor start penpot`). Since DEN-835 the stack has:

| Service | Port | Used for |
|---|---|---|
| `penpot-frontend` | 9000 | the web UI |
| `penpot-backend` | 9001 | the RPC API (`/api/rpc/command/*`), with the `enable-access-tokens` flag |
| `penpot-exporter` | 9002 | asset and SVG export |

`dendrite motor health penpot` probes all three ports and lists each as UP or DOWN.

## Create the token

1. Open `http://localhost:9000`, sign in (`PENPOT_USER_EMAIL` / `PENPOT_USER_PASSWORD` in `.env`).
2. Profile > Access tokens > New token. Copy it when it is shown: Penpot never shows it again.
3. Put it in the empty slot: run the command below in a terminal, paste the token (it is not shown) and press Enter. `read` keeps the token out of the shell's history. `secrets ensure --generate` never invents this value, because only Penpot can issue it.

   ```bash
   read -rs T && dendrite soma secrets ensure --set PENPOT_ACCESS_TOKEN="$T"
   ```

The client in `pkg/ui/penpot/rpc` reads `PENPOT_ACCESS_TOKEN` (and `PENPOT_BACKEND_URL`, default `http://127.0.0.1:9001`). It sends `Authorization: Token <token>` and never writes the token into an error.

Then connect the project to its file and check everything at once with `dendrite cortex design connect` and `dendrite cortex design doctor` ([penpot-design-workflow.md](penpot-design-workflow.md)).

## Apply the flags to a running stack

A restart keeps the old environment (DEN-441), so stop and start:

```bash
cp stacks/compose.penpot.yaml ~/.dendrite/stacks/compose.penpot.yaml   # motor reads this copy
dendrite motor stop penpot && dendrite motor start penpot
docker inspect dendrite-penpot-backend --format '{{range .Config.Env}}{{println .}}{{end}}' | rg PENPOT_FLAGS
```

## Attach a design to a ticket

In Penpot select one board and copy its link, then:

```bash
dendrite chronos design link DEN-123 'http://localhost:9000/#/workspace?file-id=...&page-id=...&board-id=...' --ac 2
dendrite chronos context DEN-123
```

`chronos context` (and the MCP tool `dendrite_query_context`) then lists the design tokens and components the board uses:

```text
Design:
  - [AC-2] board Button (120x40, Page 1) of UI library: http://localhost:9000/#/workspace?...
    tokens: color.on-primary = {color.white} -> #FFFFFF (color, brand); color.primary = #3366FF (color, brand)
    components: Button (variant: ghost|primary)
```

## Check the code against the design

```bash
dendrite chronos design check DEN-123
```

compares the linked tokens with the CSS custom properties (`color.primary` is `--color-primary`) and the variant properties with the props of the component's file, and keeps the differences in one comment on the ticket:

```text
[!] The Penpot design and the code differ in 2 place(s):
- prop Button.variant: design ghost|primary, code no such prop: it has size (src/Button.svelte)
- token color.primary: design #3366FF, code #ff0000 (src/app.css)
```

`chronos finish` runs the same check. A difference blocks it only after `dendrite directive set design.drift_gate=true`. A theme that differs while another agrees, and a prop the file does not show (`...rest`, `forwardRef`, an imported type), is a `note:` line and never blocks. What counts as drift is in `docs/specs/penpot/README.md`.

## Without Penpot

Without a link Penpot is not called. When Penpot is down or the token is missing, the context prints as usual with one `note:` line. The types are in `docs/specs/penpot/README.md`.

The reader is checked against a running Penpot with `go test -tags penpotlive -run TestLiveFile ./pkg/ui/penpot/design`. It reads the file `dendrite-scratch` and compares it with the captured answer in `pkg/ui/penpot/penpottest/testdata`; `PENPOT_LIVE_FILE=<file id>` reads another file and only checks that it parses.

## Read designs as an agent

`dendrite inter serve` lists the hub's read-only `penpot_*` tools (see [mcp-upstreams.md](mcp-upstreams.md) for the browser and canvas tools). They read every design the token's owner can read. Reference pages are in `docs/mcp/`.

| Tool | Gives |
|---|---|
| `penpot_files` | the designs, with project and team |
| `penpot_pages`, `penpot_frames`, `penpot_frame` | pages, boards, and one board's layout, text and applied tokens |
| `penpot_tokens`, `penpot_tokens_css` | the design tokens, as data or as CSS custom properties |
| `penpot_components` | components with their variants |
| `penpot_export_svg` | always an error: Penpot's exporter takes a signed-in session and refuses access tokens |

Without a token or without Penpot the server starts as usual, and a call says what is missing. To check the whole way:

```bash
dendrite motor start penpot --verify-mcp            # exit code 1 when Penpot does not answer or refuses the token
dendrite inter call penpot_files '{"query":"library"}'
```

CI runs the tools on recorded answers. To run them on your Penpot, through a freshly built binary, export `PENPOT_ACCESS_TOKEN` and run `go test -count=1 -tags penpotlive -run TestLivePenpot ./cmd/dendrite`. It reads the designs `dendrite-scratch` and `dendrite-scratch-hub`, writes nothing, and fails when Penpot or the token is missing.
