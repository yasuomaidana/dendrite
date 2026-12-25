# Browser and canvas tools: MCP upstreams

`dendrite inter serve` can also list the tools of other MCP servers. They are off by default: no Node.js, network or Penpot is needed to start the server.

| Name | Tools | Needs |
|---|---|---|
| `playwright` | `playwright_*`: a headless browser, from the version of `@playwright/mcp` that `dendrite-mcp-hub` pins | `npx` and Chrome |
| `official_penpot` | `official_penpot_*`: Penpot's own MCP server, which can edit the canvas | that server at `http://localhost:4401/mcp`, and a person's browser tab with the Penpot plugin connected |

To read designs you need neither: the `penpot_*` tools are always there ([penpot-access-token.md](penpot-access-token.md)).

## Turn one on

```bash
dendrite inter serve --upstream playwright
DENDRITE_MCP_UPSTREAMS=playwright,official_penpot dendrite inter serve    # the same for a server config
```

The tools of an upstream that is on are listed in every profile. `--upstream` cannot be combined with `--synapse`, whose server has only the tools of the synapse.

## See what is running

```bash
dendrite inter call dendrite_upstream_status
```

The MCP tool `dendrite_upstream_status` says for each upstream `disabled`, `ok: N tools`, `not answering: <why>` or `unavailable: <why>`.

## What to expect

- The server answers `initialize` at once. The list of tools waits until the upstreams have answered, for at most a minute. The first run of `playwright` downloads the package; on a slow network run `npx -y @playwright/mcp@<version> --version` once before.
- The first browser call takes about a minute until the hub answers a question that Playwright asks its client (DMCP-46); later calls are fast. A call may take two minutes before it is given up.
- Screenshots and traces go to `.dendrite/playwright/<working copy>`.
- The Playwright server and its browser stop when the client closes stdin, on Ctrl-C, and when dendrite is terminated or its terminal closes. One that does not leave within 2 s is killed; on a machine so busy that this happens to Playwright, a helper process of its browser can stay for a minute or two before it ends by itself. After `kill -9` of dendrite nothing can stop them, except that `@playwright/mcp` leaves by itself when its stdin closes.
- An upstream inherits the environment of dendrite, including the keys it loads from `.env` (DMCP-47 asks the hub for a way to choose).

## Check it for real

```bash
go test -count=1 -timeout 5m -tags playwrightlive -run TestLivePlaywright ./cmd/dendrite
```

It opens a local page in a real browser through a freshly built binary, then terminates dendrite and checks that no process is left.
