# Test Intelligence research brief (DEN-952a)

Verified on 2026-11-30 (19:49 UTC) on the development machine (macOS, 24 GB). Every claim below quotes the command that proves it. "UNVERIFIED" marks what could not be checked, with the reason.

## 1. fastembed (Rust)

```
$ cargo search fastembed --limit 3
fastembed = "7.8.0"                   # Library for generating vector embeddings, reranking locally.
```

Source of `fastembed-7.8.0`, fetched with `cargo fetch` into a throwaway project (nothing built):

```
src/models/text_embedding.rs:30:    BGESmallENV15,
src/models/text_embedding.rs:74:    JinaEmbeddingsV2BaseCode,
src/models/reranking.rs:11:    BGERerankerV2M3,
src/lib.rs:8://! - [`Bgem3Embedding`] - dense + sparse + ColBERT in a single pass (BGE-M3)
src/lib.rs:169:pub use crate::models::bgem3::Bgem3Model;
Cargo.toml:14:rust-version = "1.88"
```

- `JinaEmbeddingsV2BaseCode` and `BGESmallENV15` are `fastembed::EmbeddingModel` variants; `BGERerankerV2M3` is a `RerankerModel` variant (used through `TextRerank`).
- **BGE-M3 is not an `EmbeddingModel` variant.** It is a separate API, `Bgem3Embedding` with `Bgem3Model` and `Bgem3InitOptions`, which returns dense, sparse and ColBERT vectors in one pass. DRAG-134 keeps `JinaEmbeddingsV2BaseCode` as the default and treats BGE-M3 as a later option.
- MSRV 1.88.

## 2. Model footprint

UNVERIFIED. Measuring RSS means building fastembed with ONNX Runtime and downloading each model, which takes several GB. That measurement belongs in DRAG-134, which adds the dependency behind its `fastembed` feature: `benches/bind.rs` records RSS and p50 for JinaEmbeddingsV2BaseCode, BGESmallENV15 and BGERerankerV2M3. Until then, the budget rule of the machine applies: no model above 2 GB.

## 3. Playwright

```
$ npm view @playwright/mcp version
0.0.86
$ npm view @playwright/test version
1.65.1
$ npx -y @playwright/mcp@0.0.86 --help | grep -iE 'snapshot|headless|output-dir'
  --headless                            run browser in headless mode, headed by
  --output-dir <path>                   path to the directory for automatically
  --snapshot-boxes                      include each element's bounding box as
  --snapshot-mode <mode>                when taking snapshots for responses,
$ npx -y -p @playwright/test@1.65.1 playwright init-agents --help
Usage: npx playwright init-agents [options]
  --loop <loop>        Agentic loop provider (choices: "claude", "codex",
                       "copilot", "opencode", "vscode", "vscode-legacy")
  -c, --config <file>  Configuration file to find a project to use for seed test
  --project <project>  Project to use for seed test
  --prompts            Whether to include prompts in the agent initialization
```

`--snapshot-mode`, `--headless` and `--output-dir` exist in 0.0.86, and `init-agents --loop=claude` exists in @playwright/test 1.65.1. The minimum version that introduced `init-agents` was not checked (the README says ≥ 1.56); pin 1.65.1.

## 4. k6 and mcp-k6

```
$ k6 version
(eval):1: command not found: k6
$ brew info --json=v2 k6        # stable version only, not installed
k6 (homebrew): 2.4.0
$ gh api repos/grafana/mcp-k6
mcp-k6: archived=false pushed_at=2026-11-26T13:07:07Z license=AGPL-3.0
mcp-k6 latest release: v0.7.0 2026-10-05T14:54:19Z
$ gh api repos/grafana/mcp-k6/readme | grep -i experimental
An **experimental** MCP (Model Context Protocol) server for k6, written in Go. ...
> This project is still experimental. Expect sharp edges, ...
Use [xk6](https://github.com/grafana/xk6) to build a custom k6 binary that embeds mcp-k6 as a `k6 x mcp` subcommand.
```

- k6 is not installed on this machine; Homebrew's stable version is 2.4.0.
- **`k6 x mcp` is not part of stock k6**: it needs a custom binary built with xk6.
- **mcp-k6 is AGPL-3.0 and experimental.** It is used only as a separate process (spawned and spoken to over stdio, never linked), but the license choice is the user's. See the verdict table.

## 5. har-to-k6

```
$ npm view har-to-k6 version time.modified
version = '0.14.17'
time.modified = '2026-10-21T14:21:30.821Z'
$ gh api repos/grafana/har-to-k6
har-to-k6: archived=false pushed_at=2026-11-24T22:04:27Z license=Apache-2.0
```

Maintained (a push 6 days ago, a release last month), not archived, Apache-2.0.

## 6. rstest-bdd

```
$ cargo search rstest-bdd --limit 3
rstest-bdd = "0.6.0"           # A BDD testing framework for Rust, built on rstest.
rstest-bdd-macros = "0.6.0"    # Procedural macros for the rstest-bdd testing framework.
rstest-bdd-0.6.0/Cargo.toml:14:rust-version = "1.88"
```

## 7. Constrained decoding

Ollama, `/api/chat` with a two-field `format` schema:

```
$ curl -s localhost:11434/api/chat -d '{"model":"qwen3:4b","stream":false,"format":{...},"messages":[...]}'
qwen3:4b -> {"action": "click", "ok": true}
```

LiteLLM gateway, `response_format: {type: "json_schema", json_schema: {strict: true, schema: ...}}`:

```
$ curl -s localhost:4000/v1/chat/completions -d '{"model":"local-coder","response_format":{"type":"json_schema",...},...}'
local-coder -> {
  "action": "click",
  "ok": true
}
```

Both answer with schema-shaped JSON. DEN-955 sends the step schema this way (`llmchat.Client.Schema`).

## 8. cukereuse (arXiv:2604.20462)

- Paper: "Deja Vu at Scale: Paraphrase-Robust Detection of Duplicate Gherkin Steps in Behaviour-Driven Software Testing with Sentence-Transformer Embeddings and a 1.1M-Step Open Benchmark"; the arXiv page is CC BY 4.0.
- The abstract says the detector "layers exact hashing, normalised Levenshtein, sentence-transformer cosine, and a Levenshtein-banded hybrid". It names the layers but does not say they run as a cascade; the cascade order in README section 2 is our design.
- Release: `github.com/amughalbscs16/cukereuse-release`. `LICENSE` reads "Apache License Version 2.0" (GitHub's detector reports NOASSERTION, probably because of the separate NOTICE file).
- Labelled pairs: `corpus/labeled_pairs.jsonl`, 1,020 lines, 336,725 bytes. One JSON object per line: `{"id", "text_a", "text_b", "cos", "lev", "cos_band", "label" (0|1), "labeler", "rule"}`. The rubric is `corpus/LABELING_RUBRIC.md`.

## Verdicts

| Item | Pinned version or fact | Verified | Changes README section 1 |
|---|---|---|---|
| fastembed | 7.8.0, MSRV 1.88 | yes | yes: BGE-M3 is `Bgem3Embedding`, not an `EmbeddingModel`; default stays JinaEmbeddingsV2BaseCode |
| fastembed model RAM/disk | — | no (deferred to DRAG-134 bench) | no |
| @playwright/mcp | 0.0.86 (`--snapshot-mode`, `--headless`, `--output-dir`) | yes | no |
| @playwright/test | 1.65.1 (`init-agents --loop=claude`) | yes | no |
| k6 | 2.4.0 (Homebrew stable), not installed here | partly | no |
| grafana/mcp-k6 | v0.7.0, AGPL-3.0, experimental, needs an xk6-built k6 | yes | **yes: needs a license decision before DMCP-41 pins it** |
| har-to-k6 | 0.14.17, Apache-2.0, maintained | yes | yes: it was "unverified", now maintained |
| rstest-bdd | 0.6.0, MSRV 1.88 | yes | no |
| Constrained decoding | Ollama `format` and LiteLLM `json_schema` both work | yes | no |
| cukereuse | Apache-2.0 release; 1,020 labelled pairs in `corpus/labeled_pairs.jsonl` | yes | slightly: the paper layers the strategies; the cascade order is ours |

## 9. Gold set (DEN-952b)

`goldset.jsonl`: 160 labelled steps, 80 Go (from Dendrite) and 80 Rust (from dendrite-core-rs and dendrite-rag-rs), 40 of them NONE (25%). Each row is `{step, lang, repo, gold_symbol|null, gold_file|null, source_file}`; `pkg/testintel/eval` reads it and `TestGoldsetSchema` holds it to these numbers.

TypeScript rows come from private projects, so they are not committed: `mine_goldset.py` writes them to `~/.dendrite/testintel/goldset-private.jsonl` (60 rows on the development machine), and the evaluation (DEN-957) adds them when the file is there.

How it was mined (`mine_goldset.py`, run 2026-12-02 with dendrite-core built from core-rs `main` at DCORE-37):

- `extract.tests` lists the specs and helpers of every file. A spec's step is its title (TypeScript) or its name made into words (`TestBindCachesUntilInvalidated` is "bind caches until invalidated"); one-word names are dropped.
- The gold helper is the first helper of the same repository that the spec's own lines call, or that it takes as an rstest fixture. Assertion helpers (`Contains`, `Equal`, `Check`, `Expect*`, `assert*`, ...) are skipped: a step reuses what sets up or acts, not what checks. A spec that calls no helper is NONE: it inlines its logic.
- Exported functions in TypeScript test-support modules (`*harness*`, `*test-utils*`) count as helpers. The extractor does not see them yet; DCORE-38 asks core-rs to.
- Rows are sampled per language with a fixed seed (951), at least a quarter NONE where available (`--per-lang`, 80 for the committed set).

Limits, to read before trusting thresholds calibrated on it:

- These are automatic labels (a silver set), not hand labels. Generic helpers still appear as gold: `project` (26 rows, a Rust fixture), `WriteFile` (15) and `New` (4). Review a sample of 30 rows by hand before DEN-957 fixes the thresholds.
- The Rust rows lean on rag-rs (62 of 80): core-rs specs rarely call shared helpers.
- In the local TypeScript rows, one harness function is the gold of almost every bound row, and until DCORE-38 lands `test_rag.bind` cannot find it, so TypeScript recall measures the extractor gap as well as ranking.

`cukereuse-pairs.jsonl` is the cukereuse release's `corpus/labeled_pairs.jsonl` (1,020 rows, commit `6fd17293`), redistributed under Apache-2.0 with its `cukereuse-NOTICE`. It calibrates near-duplicate detection (`label` 1 = same step), not step-to-helper binding.
