# From a Penpot design to code

Start here: the whole way for a new project, from the first connection to the merge. Details are in [penpot-access-token.md](penpot-access-token.md) (token, single commands), [mcp-upstreams.md](mcp-upstreams.md) (browser and canvas tools) and `docs/specs/penpot/README.md` (types and rules). The last full run against a real Penpot is in `docs/specs/penpot/validation-2026-12-25.md`.

## The flow

```bash
# Once for each project
dendrite soma prepare                                            # MCP servers, skills and git hooks
dendrite cortex design connect '<file-url>'                      # the Penpot file the project is built from
dendrite cortex design doctor                                    # exit code 0: ready
dendrite test index                                              # the test helpers that already exist

# For each ticket
dendrite work new DEN-123                                        # a working copy of its own, claimed
dendrite chronos design link DEN-123 '<board-url>' --ac 1        # the board the ticket is about
dendrite chronos context DEN-123                                 # its tokens and components
dendrite test plan --comment DEN-123 "<what the user does and sees>"
#   write the failing test, then the component
dendrite test run --e2e <spec>                                   # in a real browser; needs @playwright/test in the project
dendrite chronos design check DEN-123                            # design against code
dendrite quantal --ticket DEN-123
dendrite chronos finish DEN-123                                  # gate, acceptance review and the same design check
```

After the pull request is merged, run `git pull` on `main` in the main checkout. The post-merge hook then shows what it would write to the linked designs, or writes it when the project has turned that on ([What stays off](#what-stays-off)).

Name things alike, because names connect the two sides: the token `color.primary` is `--color-primary`, the component `Button` is `Button.tsx` or `Button.svelte`, and a variant property is a prop.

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
- the optional parts: Penpot's interactive MCP server, `dendrite test plan` and `dendrite test run`, Bun or `npx` for browser tests ([which one](mcp-upstreams.md#choose-bun-or-npx)), `k6` for load tests, and the sidecars `dendrite-core` and `dendrite-rag`.

`--json` gives the same as data: `ok`, `checks` (`name`, `status`, `detail`, `fix`) and `limits`.

## What stays off

`connect` turns nothing on. Two directives are a person's decision:

```bash
dendrite directive set penpot.sync=true         # after a merge, write the status of the code to the designs that tickets link
dendrite directive set design.drift_gate=true   # a difference between design and code blocks chronos finish
```

Both ask for a confirmation, because they change `.github/dendrite/directives.toml`; commit that file. The back-sync writes only to designs that a ticket links, and only to the annotation of a component. The connected file alone does not count. `dendrite hook post-merge --dry-run` shows what it would write.

The links are local (`.dendrite/`, never committed), shared by all working copies of one checkout. The merge has to arrive in the checkout that has them.

## The skill for agents

`dendrite soma prepare` writes the skill `dendrite-design` for every agent (`.agents/skills`, `.gemini/skills`, `.claude/skills`). It leads through the ticket, `chronos context`, `dendrite test plan`, building, `dendrite test run` and `chronos design check`, and says what to do when a command is missing.

## Known limits

- **SVG export.** `penpot_export_svg` always answers with an error: Penpot's exporter needs a signed-in session and refuses access tokens. A person has to export the SVG.
- **Helper suggestions are often wrong** (precision at 1 was measured as 0.083), and a right one can be missed: it stays below the cutoff and the plan says `CREATE_NEW`. Read a helper before you use it, and look once with `dendrite rag search --corpus test_helpers "<step>"` before you write one. Plans say `DEGRADED (bind)` because no reranker runs by default (DEN-1107). Without any model the plan still comes, with rougher steps.
- **First list of tools.** An MCP upstream that needs more than 5 s to start is missing from it. Ask for the list again; see [mcp-upstreams.md](mcp-upstreams.md).
- **Skills need a scan in each repository.** The first commit of the generated skills is refused until each one is scanned (`dendrite immune scan <directory>`). `dendrite-design` is held by the scanner, but Dendrite accepts the unchanged text that it ships, so you do not need `dendrite immune allow`. If you change the text, a person decides again. See [shipped-skills.md](shipped-skills.md).
- **Names that only differ in separators** (`color.on-primary` and `color.onprimary`) are paired by their exact spelling. When that does not decide, `chronos design check` lists them as "names that cannot be told apart"; rename one of them.
- **A `var()` with a name the code does not have** (`var(--blue500)` beside `--blue-500`) is not followed, as in CSS. The check names the token, the reference and the property that looks like it; correct the reference.
- **Themes are not told apart**, and typographies, shadows and props the file does not show are notes, not differences.
- **Load tests** need `k6`, which is optional.
