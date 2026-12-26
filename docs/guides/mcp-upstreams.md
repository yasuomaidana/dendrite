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

## Start Penpot's own server

Only for work on the canvas with a person present:

```bash
COREPACK_HOME="$HOME/.cache/penpot-mcp/corepack" COREPACK_ENABLE_DOWNLOAD_PROMPT=0 CI=1 \
  npx -y -p corepack@0.37.0 -p @penpot/mcp@2.15.4 -c 'corepack install -g pnpm@10.31.0 && exec penpot-mcp'
```

It builds itself first, which takes a minute, and is ready when it prints `Modern Streamable HTTP endpoint`. `corepack` is named because Node.js 25 and later do not include it, and `pnpm` because version 12 refuses the package. `COREPACK_HOME` keeps this `pnpm` apart from yours.

1. Open the design in Penpot, in Chrome. Open Plugins in the main menu, install `http://localhost:4400/manifest.json` and open the plugin.
2. Click "Connect to MCP server", and allow access to the local network when Chrome asks. Leave the plugin window open: closing it ends the connection.
3. `DENDRITE_MCP_UPSTREAMS=official_penpot dendrite inter call official_penpot_execute_code '{"code":"return penpot.currentPage.name"}'` answers with the name of the page. "No Penpot plugin instances are currently connected" means that step 2 is missing.

The plugin warns when its version is not Penpot's own (there is no 2.18 of the package). It can write to every design you open while it is connected. Ctrl-C stops the server.

## See what is running

```bash
dendrite inter call dendrite_upstream_status
```

The MCP tool `dendrite_upstream_status` says for each upstream `disabled`, `connecting: <what to do>`, `ok: N tools`, `not answering: <why>` or `unavailable: <why>`.

## What to expect

- With no upstream on, nothing waits. With one on, the server still answers `initialize` at once, and the first list of tools waits for the upstreams until 5 s after the start. When one needs longer, the list has Dendrite's own tools only and `dendrite_upstream_status` says `connecting`. The upstream gets a minute to connect; its tools are listed after that, but the server cannot announce them yet (DMCP-48), so ask for the list again or reconnect the server in your client once the status says `ok`.
- The first run of `playwright` downloads the package. To have its tools in the first list, run `npx -y @playwright/mcp@<version> --version` once before.
- The first browser call also starts the browser, which takes a few seconds. A call may take two minutes before it is given up.
- The Playwright server does not get dendrite's keys and access tokens, also not the ones from `.env`. See [What the Playwright server gets](#what-the-playwright-server-gets). `official_penpot` is reached over HTTP and gets no environment.
- Screenshots and traces go to `.dendrite/playwright/<working copy>`.
- The Playwright server and its browser stop when the client closes stdin, on Ctrl-C, and when dendrite is terminated or its terminal closes. One that does not leave within 2 s is killed; on a machine so busy that this happens to Playwright, a helper process of its browser can stay for a minute or two before it ends by itself. After `kill -9` of dendrite nothing can stop them, except that `@playwright/mcp` leaves by itself when its stdin closes.

## What the Playwright server gets

Of dendrite's environment variables, the Playwright server gets only these, when they are set:

- `PATH`, `HOME`, the user and shell names, the temporary and XDG cache and config directories, and their Windows counterparts
- the locale and `TZ`
- `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`, `NO_PROXY`, `SSL_CERT_FILE` and `SSL_CERT_DIR`. A proxy address can contain a password, and the server sees it
- `NODE_OPTIONS`, `NODE_PATH` and the certificate and proxy settings of Node.js; the registry, cache, prefix, config file, proxy and certificate settings of npm (`npm_config_registry`, `npm_config_userconfig`, ...)
- `PLAYWRIGHT_BROWSERS_PATH` and `PLAYWRIGHT_DOWNLOAD_HOST`

The exact list is `upstream.NodeEnv()` in `dendrite-mcp-hub`, plus the two Playwright names. Dendrite has no setting to pass others: `PLAYWRIGHT_MCP_*` variables and npm access tokens in variables have no effect. Put an npm access token in your `.npmrc`, which npm reads by itself. The server can still read files that your user can read.

## Check it for real

```bash
go test -count=1 -timeout 5m -tags playwrightlive -run TestLivePlaywright ./cmd/dendrite
```

It opens a local page in a real browser through a freshly built binary, fails when that first call takes 15 s or more, then terminates dendrite and checks that no process is left.
