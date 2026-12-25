# From a Penpot design to code

How to connect a project to its Penpot file, and how a person or an agent then works from a design. The access token and the single commands are explained in [penpot-access-token.md](penpot-access-token.md), the types and rules in `docs/specs/penpot/README.md`.

## Connect the project

```bash
dendrite cortex design connect 'http://localhost:9000/#/workspace?team-id=...&file-id=...'
dendrite cortex design doctor
```

`connect` stores the file in the project's local state (`.dendrite/canvas_relations.json`) and reads it once. Open the file in Penpot and copy the address of the page; a link to a board connects the board's file. A second `connect` replaces the first. No other file of the project changes, and nothing is written to Penpot.

| What happens | Result |
|---|---|
| Penpot does not know the file, or the token's owner may not read it | nothing is stored |
| Penpot is down, or the token is missing or refused | the link is stored, the command fails and says what to do |

The connected file is the project's main design. To say which board a ticket is about, link it: `dendrite chronos design link DEN-123 '<board-url>' --ac 2`.

## Check what is missing

`dendrite cortex design doctor` changes nothing. All checks run at the same time, each for at most 5 seconds, so it answers within seconds also when Penpot is down.

| Check | Fails (`[✗]`, exit code 1) | Repair |
|---|---|---|
| `service` | Penpot does not answer | `dendrite motor start penpot`, or set `PENPOT_BACKEND_URL` |
| `token` | `PENPOT_ACCESS_TOKEN` is empty or refused | `read -rs T && dendrite soma secrets ensure --set PENPOT_ACCESS_TOKEN="$T"`, then paste the token |
| `file` | not connected, gone, or not readable for the token's owner | `dendrite cortex design connect '<file-url>'` |
| `mcp tools` | the `penpot_files` tool cannot read the designs | `dendrite motor start penpot --verify-mcp` |
| `hook` | `penpot.sync` is on and the post-merge hook is not installed, or `directives.toml` cannot be read | `dendrite soma prepare`, or correct the file |

A `[!]` line is a warning and never fails the command:

- a check that could not run because of another one ("repair `token` first"), so each cause is named once;
- `agents`: the MCP configuration or the `dendrite-design` skill is missing (`dendrite soma prepare`);
- `hook`, as long as `penpot.sync` is off;
- the optional parts: Penpot's interactive MCP server, `dendrite test plan` and `dendrite test run`, `npx` for browser tests, `k6` for load tests, and the sidecars `dendrite-core` and `dendrite-rag`.

`--json` gives the same as data: `ok`, `checks` (`name`, `status`, `detail`, `fix`) and `limits`.

## What stays off

`connect` turns nothing on. Two directives are a person's decision:

```bash
dendrite directive set penpot.sync=true         # after a merge, write the status of the code to the designs that tickets link
dendrite directive set design.drift_gate=true   # a difference between design and code blocks chronos finish
```

The back-sync writes only to designs that a ticket links. The connected file alone does not count.

## The skill for agents

`dendrite soma prepare` writes the skill `dendrite-design` for every agent (`.agents/skills`, `.gemini/skills`, `.claude/skills`). It leads through the ticket, `chronos context`, `dendrite test plan`, building, `dendrite test run` and `chronos design check`, and says what to do when a command is missing.

## Known limits

- `penpot_export_svg` always answers with an error: Penpot's exporter needs a signed-in session and refuses access tokens. A person has to export the SVG.
- An MCP upstream that needs more than 5 s to start is missing from the first list of tools. Ask for the list again; see [mcp-upstreams.md](mcp-upstreams.md).
- `dendrite test plan` and `dendrite test run` are not in every release. The helpers that `test plan` suggests are often the wrong ones (precision at 1 was measured as 0.083), so read a helper before you use it.
