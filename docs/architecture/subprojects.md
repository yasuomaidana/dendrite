# Sub-Project Map & Responsibilities

Dendrite is split into sibling repositories that `dendrite pool` keeps in sync. This page is the control plane's index of who owns what. Each sub-project owns its technical specification (`docs/ARCHITECTURE.md`) and its `RESPONSIBILITIES` boundary document.

The boundary comes from [2026-10 Quality Audit & Execution Plan §5](./2026-10-quality-audit-execution-plan.md). Tickets were relocated in Plane on 2026-10-18; see the relocation section below.

## Repositories

| Repository | Path | Language | Plane project | Extraction umbrella | Technical specification |
|---|---|---|---|---|---|
| **dendrite-control** (this repo) | `~/GoLandProjects/Dendrite` | Go | `DEN` (Dendrite Core) | — | this page |
| **dendrite-mcp-hub** | `../dendrite-mcp-hub` | Go | `DMCP` | DEN-971 | [dendrite-mcp-hub `docs/ARCHITECTURE.md`](https://github.com/yasuomaidana/dendrite-mcp-hub/blob/main/docs/ARCHITECTURE.md) |
| **dendrite-core-rs** | `../dendrite-core-rs` | Rust | `DCORE` | DEN-972 | [dendrite-core-rs `docs/ARCHITECTURE.md`](https://github.com/yasuomaidana/dendrite-core-rs/blob/main/docs/ARCHITECTURE.md) |
| **dendrite-git-rs** | `../dendrite-git-rs` | Rust | `DGIT` | DEN-973 | [dendrite-git-rs `docs/ARCHITECTURE.md`](https://github.com/yasuomaidana/dendrite-git-rs/blob/main/docs/ARCHITECTURE.md) |
| **dendrite-rag-rs** | `../dendrite-rag-rs` | Rust | `DRAG` | DEN-974 | [dendrite-rag-rs `docs/ARCHITECTURE.md`](https://github.com/yasuomaidana/dendrite-rag-rs/blob/main/docs/ARCHITECTURE.md) + `docs/specs/` |
| **embedag** | `~/RustRoverProjects/embedag` | Rust | `EMBEDAG` (Milestone 9 imported from `DEV_STATUS.md`) | DEN-051 / 068 / 074 | [embedag `doc/22_Dependency_Resolution_and_Merkle_Delta_API.md`](https://github.com/yasuomaidana/embedag/blob/main/doc/22_Dependency_Resolution_and_Merkle_Delta_API.md) |

## Projects and synapses rule

Every repository we can modify is a Plane project, and repositories that depend on each other share a synapse (rule 3 in `AGENTS.md`).

- **Link file:** each repository keeps `.dendrite/plane.json` (identifier, project UUID, workspace) next to `.dendrite/project.id`. `.dendrite/` is local tool state and is never committed (`dendrite soma prepare` gitignores it; `dendrite soma migrate-state` untracks it in existing repositories). `dendrite chronos …`, `dendrite sync` and agents use that board when run inside the repository; `PLANE_PROJECT_ID` still overrides it, and Dendrite Core is the fallback.
- **Worktrees and clones:** a linked worktree (`dendrite-work/…`) shares the main checkout's `.dendrite/`, resolved through `git rev-parse --git-common-dir`. The global index `~/.dendrite/projects.json` also records each project's `root_commit` (its first commit) and Plane binding, so a fresh clone, which has no `.dendrite/`, gets its `dpid_` ID back from the index (same root commit and normalized remote) when `dendrite chronos project ensure` registers it, and `LinkForDir` falls back to the indexed Plane binding. A fork with a different remote gets a new ID.
- **Commands:** `dendrite chronos project ensure [dir] [--identifier ID] [--import DEV_STATUS.md]` adopts or creates the project, converges its states onto the canonical set and writes the link. `dendrite chronos project audit` checks the rule across the project folders (direct children, plus repositories one level inside plain grouping folders; linked worktrees are skipped). Editable means the origin belongs to the GitHub user or one of their organizations, or the repository has no remote.
- **State on 2026-10-19:** the audit over `~/GoLandProjects`, `~/RustRoverProjects`, `~/PycharmProjects`, `~/AndroidStudioProjects` and `~/Projects` finds 28 editable repositories (owners: the GitHub login and its organizations, from `gh`) in 27 Plane projects (`iml` is a second clone of introduction-to-machine-learning and shares INTROML). Three synapses: `dendrite-ecosystem` (this repo, the four sub-projects and embedag), `docula-embedag` (docula's `docula-rag` depends on `embedag-rag`) and `kakebo` (kakebo depends on kakebo-data-model, which kakebo-specs documents). `rqlite` is a third-party clone and is not a project.

## Who owns what

- **dendrite-control** owns:
  - the CLI (`cmd/dendrite`)
  - environment provisioning (`pkg/env`, `pkg/installer`)
  - the LiteLLM gateway (`pkg/gateway`)
  - the Plane tracker (`pkg/tracker`)
  - agent job orchestration (`pkg/agentjobs`)
  - multi-project sync (`pkg/pool`)
  - the server and UI (`pkg/server`, `pkg/ui`)
  - CI and quality gates

  Where a sidecar has fully replaced a Go implementation, Dendrite only coordinates it and has no fallback; this is the case for retrieval (`dendrite-rag`). The other sidecars still have an in-process Go fallback until they reach parity.
- **dendrite-mcp-hub** owns:
  - the MCP JSON-RPC server, tool registry, result and schema helpers and the tool probe (`pkg/mcpserver`), re-exported by Dendrite's `pkg/mcpserver`
  - the generic MCP client (`pkg/mcpclient`)
  - the JetBrains bridge (`pkg/jetbrains`)
  - cross-language contract drift monitoring (`pkg/polyglot/contract`)
  - upstream MCP bridges: Penpot, Plane AI, Engram, REA
  - IDE plugin adapters
- **dendrite-core-rs** owns:
  - tree-sitter signature folding and last-complete-node detection
  - complexity metrics and CFG slices
  - BLAKE3 hashing and token counting
  - changed symbols and the symbols a range defines and uses (`ast.defs_uses`)

  Implemented: complexity, folding, last-complete-node, changed symbols, defs and uses, BLAKE3 chunk identity and token estimates (estimates only; exact tokenizers are not bundled). CFG slices and the intermediate representation are not implemented. Dendrite uses it through `pkg/coreclient`; the Go analyzers in `pkg/ast` and `pkg/ai/tokenopt` are deleted (see `docs/quality/core-parity.md` for the comparison and the speed result).
- **dendrite-git-rs** owns:
  - the gitoxide hunk dependency graph
  - the semantic commit clusterer
  - the `--local-review` stacked-branch engine

  Implemented so far: hunk extraction (`git.hunks`). The hunk graph, clusterer, plan validation, apply and the stacked-branch engine are specified and not built; the Go commit flow in `pkg/vcs` and `pkg/devtool` stays until they exist.
- **dendrite-rag-rs** owns:
  - BM25 + vector hybrid retrieval
  - the content-addressed store
  - the memory sync modes (local-only, edge/WAL, push)

  Retrieval is complete: `pkg/rag` keeps only the sidecar client (`Retriever`) and the ask orchestration, and the Go indexer is gone. The search primitives in `pkg/agentsearch` and `pkg/store` are still to move.
- **embedag** owns every graph and DAG algorithm: toposort, levels, reverse dependencies, critical path, Merkle delta trees, AST similarity graphs, and Graph-RAG primitives (RRF, community detection).
  - Today the only dependent is `dendrite-rag-rs`, with feature `core`, for the Merkle delta trees. Planned: `dendrite-git-rs` for strongly connected components (EMBEDAG-83 is done) and `dendrite-core-rs` serving `dag.*` for the Go DAG code (DCORE-11).
  - New DAG code is not written in Go.

## Pending moves (marked in the code)

Go files that are going to live in another repository carry a `TODO(move:<repo>,<TICKET>)` block after their package clause: what moves, when, what stays in Go. Find them with `dendrite rag grep 'TODO\(move:'`. Until a move happens, fix bugs in the Go file but add features in the target repository.

| Go code | Moves to | Ticket | When |
|---|---|---|---|
| `pkg/tracker/dag`, `pkg/topology/validate.go` | dendrite-core-rs (`dag.*` over embedag) | DCORE-11 | after EMBEDAG-83 (SCC) and embedag ticket 9.2.2 |
| `pkg/ast/graph.go`, `pkg/agentsearch`, `pkg/store` | dendrite-rag-rs | DRAG-79 | `graph.*` and search cover the same queries; parity recorded once |
| `pkg/story/fork/git_executor.go`, `pkg/workcopy` | dendrite-git-rs (`git.worktree.*`, `git.hunks`) | DGIT-4, DGIT-7 | the sidecar methods exist |
| `pkg/vcs/reposync.go`, `pkg/vcs/orchestrator.go` | dendrite-git-rs (`git.divergence`, hunk graph, clusterer, apply) | DGIT-2, DGIT-3 | those methods exist; the branch guard stays in Go |
| `pkg/tracker/plane` HTTP code | dendrite-plane-rs (typed methods) | DPLANE-7 | the protocol minor with projects, members, checklist and doc sync is out |
| `pkg/mcpserver` | dendrite-mcp-hub (Go) | DMCP-1 | ports defined in the hub, tools moved group by group |

## Interface contract

- Each Rust crate ships a `dendrite-<x>` binary that speaks JSON-RPC 2.0 over stdio. Its schema lives in `proto/*.json`, versioned with semver.
- The Go side uses a `sidecar.Client` that does a health handshake. Until a sidecar replaces its Go implementation, `sidecar.Call` falls back to that implementation when the binary is missing; once replaced, the Go code is deleted and a missing binary is an error with install instructions (`dendrite-rag` today).
- `dendrite-mcp-hub` is a Go module (`dendrite.dev/mcphub`).

## Ticket relocation (2026-10-18)

- 39 tickets were copied from `DEN` into `DCORE`, `DRAG`, `DGIT` and `DMCP`. Each copy keeps the description, acceptance criteria, estimate, priority, dates and state (mapped by name). Relations were re-linked, and each copy carries `external_source=dendrite-relocate`.
- **`move`**: the 19 originals got a backlink comment, the `relocated` label and the `Relocated` (cancelled) state, and were then archived.
- **`split`**: the originals stay in `DEN` as umbrellas for their Go side, with a `relates_to` link to the child.
- 4 graph/DAG tickets went to embedag's `DEV_STATUS.md` (Milestone 9).
- The manifest and verification report are in `.dendrite/session/` (`relocation-manifest.csv`, `relocation-report.json`).

### Follow-up reconciliation (2026-10-18)

An audit of the live Plane data found gaps, which `reconcile_relocation.py` closed (report: `.dendrite/session/relocation-report-2026-10-18b.json`). A re-run plans zero writes.

- **DEND-202 (DEN #107)** was a `move` to embedag 9.4.1 but was still open in DEN. It now has a backlink, the `relocated` label and the `Relocated` state, and is archived. That makes **20** archived moves: 19 to Plane projects, plus this one to embedag.
- All **23** `split` originals carry the `relocated-split` label, a backlink comment and a "Relocated part" section naming the child. Their state is unchanged. DEN-051/068/074 (embedag 9.2.1/9.3.1/9.2.2) got their first backlink.
- The umbrellas DEN-971/972/973/974 now have `relates_to` links to DMCP-1/DCORE-1/DGIT-1/DRAG-1. Stale `blocked_by` links to the archived originals DEN #170 and #189 were removed; the copies DGIT-3 and DRAG-2 already carry the dependency. The same was done for 15 other live DEN tickets: each `blocked_by` an archived original now points at its sub-project copy, and no live DEN ticket depends on an archived one.
- Copy titles said "(was DEN-&lt;sequence&gt;)", which reads like a ticket ID. They now say "(was DEN #&lt;sequence&gt;)", or drop the suffix where it repeated the ticket's own number.
- DEN-997 to DEN-1016 (Synapse & mesh, created after the relocation) stay in DEN until the DEN-971 extraction. DEN-1004 to 1008, DEN-1012 and DEN-1016 have `relates_to` links to DMCP-1.
- `dendrite plane replicate` now lists sub-project tickets under their own keys (`DCORE-6`, not the copy's `DEN-018`), with their own project's states.

### Where every relocated ticket lives

| DEN original | Action | New home |
|---|---|---|
| DEN-009, DEN-028, DEN-040, DEN-063, DEN-091, DEN-093, DEND-201, DEN-808, DEN-812, DEN-930, DEN-960 | move | DMCP-22, -21, -20, -17, -14, -12, -10, -5, -4, -3, -2 |
| DEN-046, DEN-050, DEN-075, DEN-076, DEN-092, DEN-096, DEND-302, DEND-303, DEND-304, DEND-305 | split | DMCP-19, -18, -16, -15, -13, -11, -9, -8, -7, -6 |
| DEN-010, DEN-020, DEN-943 | move | DCORE-7, -5, -2 |
| DEN-018, DEN-056, DEN-942 | split | DCORE-6, -4, -3 |
| DEN-932, DEN-933 | move | DGIT-4, -3 |
| DEN-064, DEN-065, DEN-098, DEN-934 | split | DGIT-7, -6, -5, -2 |
| DEND-203, DEN-803, DEN-964 | move | DRAG-4, -3, -2 |
| DEN-037, DEN-059, DEN-060 | split | DRAG-7, -6, -5 |
| DEND-202 | move | EMBEDAG [9.4.1] |
| DEN-051, DEN-074, DEN-068 | split | EMBEDAG [9.2.1], [9.2.2], [9.3.1] (`relates_to` links since embedag got its Plane project) |

Each sub-project's `RESPONSIBILITIES` Ticket Map has the same mapping, with live states.

## Documentation that moved with the code

Since 2026-10-20 (DEN-1042) each sub-project owns the technical description of what it implements: data model, algorithms, protocol and configuration, written about the repository itself. Sibling `dendrite-*` repositories may reference each other. embedag's specification is written in its own domain, with no references to its consumers.

The Dendrite pages below keep the product view (what the feature does for the user, CLI and MCP surface, Go fallback). Each one starts with a link to the sub-project specification that holds the internals. The generated CLI and MCP references (`docs/cli/`, `docs/mcp/`) stay here, because Dendrite exposes those commands.

| Sub-project | Specification | Dendrite pages that link to it |
|---|---|---|
| dendrite-rag-rs | `docs/ARCHITECTURE.md`, `docs/specs/{chunking,retrieval,store,protocol,memory-sync,topic-memory}.md` | FEAT-022, FEAT-031, FEAT-045, `guides/asking-questions-to-dendrite.md` |
| dendrite-core-rs | `docs/ARCHITECTURE.md` | FEAT-010, FEAT-011, FEAT-030, `architecture/03-context-intelligence-re.md` |
| dendrite-git-rs | `docs/ARCHITECTURE.md` | FEAT-032, FEAT-070, FEAT-098 |
| dendrite-mcp-hub | `docs/ARCHITECTURE.md` | FEAT-014, FEAT-046, FEAT-100 |
| embedag | `doc/22_Dependency_Resolution_and_Merkle_Delta_API.md` | FEAT-029, FEAT-033, FEAT-036 |

The earlier copies (`docs/imported/`, `imports.json`) and `scripts/sync_subproject_docs.py` were removed.

## Open boundary questions

Collected from the sub-project responsibility documents. Each is to be resolved in the `proto/*.json` contracts or by a ticket.

- **Crate and binary naming:** §5 says `dendrite-core` / `dendrite-rag` / `dendrite-git`. Resolved for rag-rs (package and binary `dendrite-rag`, DRAG-9); core-rs and git-rs follow the same rule when implemented.
- **AST chunking and BLAKE3 for retrieval:** resolved: `dendrite-rag-rs` chunks with tree-sitter itself (cAST, DRAG-10) and can move to a shared parser once `dendrite-core-rs` publishes one.
- **Split packages:**
  - `pkg/agentsearch`: the search primitives go to `dendrite-rag-rs`; agent routing stays here.
  - `pkg/store`: the engine goes to `dendrite-rag-rs`; the CLI and UI stay here.
  - `pkg/rag/ask.go`: retrieval goes to `dendrite-rag-rs`; LLM routing stays here.
- **MCP wire types:** they are defined twice, in `pkg/mcpserver/types.go` and `pkg/jetbrains/types.go`; unify them in the hub.
- **Sidecar invocation from the hub:** decide whether the hub spawns its own sidecars or delegates through dendrite-control.
- **Cyclic hunk graphs:** `dendrite-git-rs` needs SCC condensation over possibly-cyclic hunk graphs. That algorithm belongs in embedag (ticket 9.5.1), not in a local Tarjan pass.

## Release references

What goes to `main` refers to a sibling repository only by a release or by the sibling's `main` branch: a `vX.Y.Z` tag, a crates.io or `go.mod` version, or `main`. Working branches (`develop`, `feature/*`, `agent/*`), commits (`rev`), pseudo-versions and local paths stay in working branches. Every member of the `dendrite-ecosystem` synapse runs `scripts/check-release-refs.sh` in a CI job named `release refs` on every pull request; `dendrite soma prepare` writes the script and the job. A deliberate exception goes in `.github/dendrite/release-refs.allow` (`path:<prefix> # reason`).
