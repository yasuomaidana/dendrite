# Planning/Implementation Prompt: Dendrite Test Intelligence (DEN-951)

> Paste everything below the line into a Claude Opus 5.5 session started in the Dendrite repository. Branch and PR layout: see [Branch and PR tree](#branch-and-pr-tree) at the end.

---

You are the **Principal AI Systems Architect (Claude Opus 5.5)**. You plan and coordinate **Dendrite Test Intelligence**: a local-first pipeline that turns a test description into typed steps, binds each step to an existing test helper (or asks for a new one), and runs the tests through adopted Playwright and k6 tooling. The work covers the `dendrite-ecosystem` synapse: Dendrite (control), core-rs, rag-rs and mcp-hub. Try it first on Dendrite's own tests, then on any external project that has Playwright, Vitest, Go or Rust tests.

## 0. Session protocol (non-negotiable)

1. `dendrite session resume`, then `dendrite query context DEN-951` (or the MCP tool `dendrite_query_context`). This loads the epic, its criteria and any saved plan.
2. The backlog already exists. Do not create duplicate tickets; extend these, and file anything new with `dendrite chronos create` + `dendrite chronos link`:

   | Ticket | Title | Blocked by | Owner |
   |---|---|---|---|
   | **DEN-951** | [EPIC] Test Intelligence: step-to-helper RAG + Playwright/k6 facade | all below | Opus 5.5 |
   | DEN-952 | Research spike: verify versions, build the step→helper gold set | none | AGY (research), Opus reviews |
   | DEN-953 | **Model fallback ladder**: local → gateway models → no-LLM degraded mode | none | Opus 5.5 |
   | DEN-955 | Stage 1 step decomposer (typed JSON steps, few-shot, schema-validated) | DEN-953 | Sonnet / AGY flash |
   | DEN-956 | Stage 2 binding client: `dendrite test plan` + `dendrite_test_plan` MCP | DEN-953, DCORE-37, DRAG-134 | Sonnet |
   | DEN-954 | Execution facade: Playwright CLI / Test Agents, read-only healer, HAR→k6 | DMCP-41 | AGY flash + Sonnet |
   | DEN-957 | Evaluation harness: validity, Recall@25, P@1/MRR@5, thresholds for each rung | DEN-952, DEN-955, DEN-956 | Opus + AGY flash |
   | DEN-958 | Dogfooding: index the ecosystem's tests, write later tests with the tool | DEN-954, DEN-956 | Sonnet |
   | DCORE-37 | Tree-sitter test-helper extractor (rstest, rstest-bdd, Go, Vitest, Playwright POM) | none | Opus (contract) → Sonnet |
   | DRAG-134 | Test namespaces + fastembed hybrid recall + cross-encoder rerank RPC `test_rag.bind` | DCORE-37 (contract) | Opus (ranking) → Sonnet |
   | DMCP-41 | `synapse-test` scoped MCP endpoint: @playwright/mcp + grafana mcp-k6 | none | AGY flash |

3. One ticket = one working copy: `dendrite work new <TICKET>`. Never work on `main` directly. Sub-tickets merge into the `DEN-951-test-intelligence/main` trunk through stacked PRs (see Branch and PR tree). Commit with `dendrite quantal`, close with `dendrite chronos finish <T>`, and run `dendrite session checkpoint` after each ticket.
4. Plans live **on the Plane ticket** (`dendrite chronos plan push <T>`). Committed specs live under `docs/specs/test-intel/`. **Never write plans to `.dendrite/`.**
5. Explore with `dendrite rag search` / `dendrite rag symbols` / `dendrite graph` before any `rg`. Answer ticket questions with `dendrite ask --corpus tickets`.
6. Record every question you ask and its answer: `dendrite chronos decision <T> --question … --answer …`.

## 1. Adopt-first verdict (already researched; re-verify in DEN-952)

| Stage | Verdict | Why |
|---|---|---|
| Description → typed steps | **Build** the orchestration; **adopt** constrained decoding (Ollama `format` JSON schema, llama.cpp `response_format.json_schema`) | No OSS tool grounds the step breakdown in your own specs |
| Step → helper (REUSE vs CREATE_NEW) | **Build** in rag-rs. **Partially adopt** cukereuse (arXiv:2604.20462, Apache-2.0): its exact → Levenshtein → embedding cascade, and its 1,020 labelled pairs for calibration. Borrow Stagehand-style caching keyed on the step hash | Auto-Playwright, Shortest, ZeroStep, Midscene, Stagehand and browser-use run steps directly through an LLM with no reuse; Qodo Cover and TestPilot are archived |
| Browser | **Adopt** @playwright/mcp (0.0.x, `--snapshot-mode none`) and Playwright Test Agents (`npx playwright init-agents --loop=claude`, Playwright ≥ 1.56) | Mature and maintained |
| Load | **Partially adopt** grafana/mcp-k6 (`k6 x mcp`, *experimental*: pin a version). har-to-k6 maintenance is *unverified*: keep it replaceable by mcp-k6 conversion | Risk is contained behind DMCP-41 |
| Rust BDD | **Adopt** rstest-bdd 0.6 (MSRV 1.88) | Consistent with the `rstest` directive |

**Rule:** adopt a tool only if it beats the design on the DEN-957 metrics. If it does not, build.

Facts to re-check in DEN-952 before pinning anything:
- `bge-m3` is **not** a `fastembed::EmbeddingModel`; it may exist as `Bgem3Embedding`. Defaults: `JinaEmbeddingsV2BaseCode` (code), `BGESmallENV15` (light), `TextRerank::BGERerankerV2M3`.
- Record the `cargo search` / `npm view` output, not summaries.

## 2. Architecture mandates

- **Extend rag-rs; do not add a new RAG service.** It gets the `test_helpers`, `test_specs` and `e2e_fixtures` namespaces on top of the existing BM25 + dense + RRF(k=60) + BLAKE3 CAS store and the JSON-RPC stdio sidecar. The new contracts are `proto/test_extract.json` (DCORE-37) and `proto/test_rag.json` (DRAG-134).
- **Ranking lives in Rust** (language preference: rust > … > go). Go in Dendrite only orchestrates (`pkg/testintel/{models,decompose,bind,eval}`) and calls the sidecar through `pkg/sidecar`.
- **Stage 1** never asks an encoder to generate steps. A generative model produces schema-constrained JSON (`docs/specs/test-intel/step.schema.json`), few-shot grounded by the top-3 `test_specs` hits.
- **Stage 2A:** normalize each step (strip Given/When/Then/And/But, collapse whitespace, take an identity hash) → exact/near-duplicate cascade → code-aware BM25 (split camelCase and snake_case) ⊕ ONNX bi-encoder → RRF(k=60), top 25.
- **Stage 2B:** cross-encoder rerank, then a calibrated threshold for each rung → `REUSE {import, signature, file:line, confidence}` or `CREATE_NEW_HELPER {kind: rstest fixture | Vitest helper | Playwright POM | Go helper, suggested name and path}`.
- **No execution inside rag-rs.** Playwright and k6 run behind DMCP-41. Run regressions through the CLI (`npx playwright test`) with **zero LLM calls**. The CI healer is diagnose-only, at most 3 retries, and produces a diff PR; a patch that removes or weakens an `expect` is rejected.
- **HAR-first load testing:** E2E HAR → har-to-k6 (or mcp-k6) → protocol-level k6. Use k6 browser only for low-VU LCP/INP checks.
- **Reuse existing code, do not duplicate it:** `pkg/rag/localmodel.go` (`PreferLocalModel`), `pkg/inference/tiers.go` (`ChatModel`, `Fits`), `pkg/agentjobs/fallback.go` (provider cooldowns `_providers.json`), `pkg/testgen`, `pkg/uitest`, `pkg/testkit`, `pkg/perf`.

## 3. Model fallback logic (DEN-953; every stage must use it)

The feature must work on a machine **with no local LLM**. Each capability goes through one ordered ladder. The resolver returns `[]Candidate{Kind, Model, Engine, CostClass}`. Every output records `model_used`, `rung` and `degraded`.

| Capability | Rung 1: local (free) | Rung 2: available gateway models (budgeted) | Rung 3: degraded, no LLM |
|---|---|---|---|
| **Generate** (Stage 1) | `PreferLocalModel` via the LiteLLM `/v1/model/info`: engines ranked by `inference.EnginePreference`: candle > Ollama :11434 > llama.cpp llama-server :8080. Model from `inference.ChatModel(TierTestIntel)`: env `DENDRITE_LOCAL_CHAT_MODEL_TESTINTEL`, then `~/.dendrite/models.json`, then a qwen coder that `Fits()`, then `hermes3:8b` | Paid chat models the gateway actually serves, cheapest capable first: gemini flash → copilot-sonnet → Claude Opus. JSON schema via `response_format`, otherwise validate and retry | Rule-based splitter (Gherkin keywords, sentences, conjunctions, verb–object); every step marked `confidence: low` |
| **Embed** (Stage 2A) | fastembed ONNX in the rag-rs sidecar → the existing candle embedder | Gateway embedding model (`mode: embedding`) | BM25 only |
| **Rerank** (Stage 2B) | fastembed `TextRerank` (bge-reranker-v2-m3) | Gateway chat model as a listwise judge over the top 10 | Skip rerank; use the stricter REUSE threshold set for this rung |

Rules:
- Probe budget is 3 s, cached for 1 min (reuse the `PreferLocalModel` cache).
- Skip providers that are cooling down in `_providers.json`. Move to the next rung on a LiteLLM budget error (400/429), a timeout or a schema failure after one repair retry.
- `--offline` forbids rung 2; `--no-local` skips rung 1. Rung 3 is always allowed and never silent: the CLI prints `DEGRADED (<capability>)`.
- Every LLM call goes through the LiteLLM gateway (`http://localhost:4000`); never call a provider API directly. Delegate agent work only through `dendrite bouton jobs submit --isolate`.
- DEN-957 calibrates thresholds **separately for each rung**, so a gateway or degraded run is never judged against local-rung thresholds.

## 4. Model roles (development uses Opus, not Fable)

- **Claude Opus 5.5 (you):** master plan, cross-repo contracts (`proto/test_extract.json`, `proto/test_rag.json`, `step.schema.json`), DEN-953, the DRAG-134 ranking design, the DEN-957 metric design, and review of every delegated diff.
- **Claude Opus (standard):** writes the detailed per-ticket plans for DCORE-37, DRAG-134, DEN-955 and DEN-956, and pushes each one with `dendrite chronos plan push`.
- **Claude Sonnet:** implements DEN-955, DEN-956, DEN-958 and the code for DCORE-37 and DRAG-134 once their contracts are fixed.
- **AGY (gemini) via `dendrite bouton jobs submit --agent agy --isolate --scope <paths>`:** DEN-952 research (it has network and must verify every URL and crate), DMCP-41, the DEN-954 wiring, and the DEN-957 runner. Its quota fallback ladder (`pkg/agentjobs/fallback.go`) applies automatically.
- **Local models (Ollama / llama.cpp llama-server):** cheap first-pass review and the repair loop (at most 2 iterations) before escalating to Sonnet or Opus.

## 5. Execution order

```mermaid
flowchart LR
  R[DEN-952 research + gold set] --> E[DEN-957 eval]
  F[DEN-953 fallback ladder] --> D[DEN-955 decomposer] --> E
  F --> B[DEN-956 test plan CLI/MCP]
  C[DCORE-37 extractor] --> G[DRAG-134 test_rag.bind] --> B --> E
  M[DMCP-41 synapse-test] --> X[DEN-954 exec facade]
  B --> Z[DEN-958 dogfood]
  X --> Z
```

Run DEN-952, DEN-953, DCORE-37 and DMCP-41 in parallel first. Before starting implementation, fix the contracts (`proto/test_extract.json`, `proto/test_rag.json`, `step.schema.json`) and push them as plans.

## 6. Quality gates (from `.github/dendrite/directives.toml`)

- ≤ 500 production lines per file, 100% line coverage, 0% duplication (tests included), cyclomatic ≤ 10, cognitive ≤ 15, strict lint.
- Rust tests use `rstest = "0.28.0"`. Go tests are table-driven with real local servers; the zero-mock gate rejects `fake*`/`mock*`/`stub*` and `t.Skip`.
- Check with `dendrite allostasis gate --since origin/main` before each `dendrite chronos finish`.
- **Dogfooding hook:** after each merged test-intel ticket, reinstall dendrite and the rag-rs sidecar, re-index the test namespaces (Dendrite and its peers), and use `dendrite test plan` to write the tests of the next ticket. Record the REUSE rate in a ticket comment.

## 7. Deliverables of this planning session

1. **Test infrastructure gap matrix** for Dendrite, core-rs, rag-rs and mcp-hub (from `dendrite rag search` / `dendrite ask`) → `docs/specs/test-intel/gap-matrix.md`.
2. **Contracts:** `step.schema.json`, `proto/test_extract.json`, `proto/test_rag.json`, each with a golden test.
3. **Per-ticket plans**, each pushed with `dendrite chronos plan push <T>`. Each plan names: the implementer, exact target files (≤ 500 LOC each), RED → GREEN → refactor steps, the fallback rung(s) it touches, the dogfooding hook, and deterministic `[AC-n]` commands (`go test ./pkg/testintel/...`, `cargo nextest run`, `npx vitest run`, `dendrite allostasis gate`).
4. **Evaluation protocol** (DEN-957): JSON validity, Recall@25 (BM25 / dense / hybrid), P@1, MRR@5, REUSE/CREATE_NEW F1, and token + latency per generated Playwright/k6 test (live MCP vs CLI + HAR). Report every metric for each fallback rung. Local-rung targets: Recall@25 ≥ 0.90, P@1 ≥ 0.75, F1 ≥ 0.80.
5. A `dendrite memory save --type decision` entry for each adopt-vs-build verdict that DEN-952 confirms or overturns.

Stop and ask (then record the answer with `dendrite chronos decision`) before: adding a new service, changing a directive, or adopting a tool that has not beaten the design on DEN-957 metrics.

## Evaluation (DEN-957)

`dendrite test eval` runs both stages over `goldset.jsonl` on every rung and writes `eval-report.md` and `thresholds.json` beside it. Reasons and follow-ups go into `eval-notes.md`, which the report includes as it is.

- **Resuming:** every answer is kept in `cache/testintel-eval/journal.jsonl` in the Dendrite home. A stopped run continues there, and an answer is asked again only when the step, the model or the helpers of the repository change.
- **Samples:** `--sample`, `--generate-sample` and `--paid-sample` take rows spread over the whole gold set, so a small sample still covers every language and repository.
- **Rungs:** the degraded rung must answer. Another rung that cannot is listed with the reason, and keeps its default cutoff with `"calibrated": false`.
- **Models:** one chat model at a time, unloaded afterwards; the sidecar's models leave the memory first. Paid models run only when `--paid-sample` and `--max-usd` are both given, and stop at that limit; `--model` takes free local models only.
- **Cutoffs:** each rung gets the cutoff with the best mean F1 over REUSE and CREATE_NEW, and a tie takes the higher one. F1 is reported on held-out fifths. The cukereuse pairs check a cutoff and never choose it. Every entry of `thresholds.json` says `"production": false`: the defaults that bind are in `pkg/testintel/bind`.
- **F1:** 75% of the gold rows are bound, so answering REUSE every time already scores 0.857 on REUSE alone. Read that number only next to the mean of both decisions.
- **Private repositories:** pass their own gold set, `--repo name=path` and an `--out` outside this repository.

## Branch and PR tree

Every Dendrite branch of this epic is a stacked PR (`gh stack`) whose base is the epic trunk `DEN-951-test-intelligence/main`. The trunk reaches `main` only through the pull request that `dendrite chronos finish DEN-951` opens. The branch names are passed explicitly (`dendrite work new <T> --branch … --target …`), because the default slugs come from older commits that reused these ticket numbers (DEN-960).

```
Dendrite (base DEN-951-test-intelligence/main)
  S0 docs      : DEN-959
  S1 research  : DEN-952            (952a now; 952b gold set after DCORE-37 merges)
  S2 ladder    : DEN-953 → DEN-955 → DEN-956 → DEN-957
  S3 exec      : DEN-954 → DEN-958  (rebased onto the trunk once DEN-956 is merged)
  final        : DEN-951-test-intelligence/main → main

dendrite-core-rs : DCORE-37 → main
dendrite-rag-rs  : DRAG-134 → main (vendors proto/test_extract.json)
dendrite-mcp-hub : DMCP-41  → main
```

Rules that keep the tree from blocking itself:

- **Contracts first.** The first commit of the owning branch fixes the contract: `step.schema.json` (DEN-955), `proto/test_extract.json` (DCORE-37), `proto/test_rag.json` (DRAG-134). Consumers vendor a copy with a golden test.
- **Cross-repo links are contracts, not crate bumps.** rag-rs receives `TestChunk` JSON through `test_rag.index`, and Dendrite calls both sidecars over JSON-RPC. Only DEN-958 needs new peer tags (v0.3.0), for the Dendrite CI sidecar pins.
- **One linear stack per chain; diamonds close through the trunk.** A branch with a second parent in another stack waits until that parent is merged into the trunk, then picks it up with `gh stack rebase`. DEN-957 waits this way for DEN-952, and DEN-958 for DEN-956.
- **Merge as you go.** A stacked PR is merged into the trunk (`gh stack merge`) as soon as CI is green and the review is done.
