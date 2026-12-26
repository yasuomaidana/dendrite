---
id: reflex
title: "dendrite reflex"
sidebar_label: "reflex"
---

# dendrite reflex

Table-driven test synthesis, Testcontainers & UI tests

## Category

Postsynaptic Effectors & Actuation

## Aliases

- `test`
- `myotatic-reflex`
- `tst`

## Subcommands

| Subcommand | Description |
| :--- | :--- |
| `auto` | Synthesize table-driven tests for a source file with a self-healing loop |
| `eval` | Measure Test Intelligence on the gold set and calibrate the REUSE threshold of every rung |
| `index` | Index the test helpers, specs and fixtures of this project and its synapse peers |
| `models` | Show which model serves each Test Intelligence capability: local, gateway, then degraded |
| `plan` | Plan a test: break a description into steps and bind each to an existing helper or a new one |
| `run` | Run end-to-end tests with Playwright (--e2e) or a load test from a HAR with k6 (--load) |
| `ui` | Run the web UI browser journeys and a WebSocket telemetry burst test |

## Flags

None

## Subcommand Reference

### `dendrite reflex auto`

Synthesize table-driven tests for a source file with a self-healing loop

```bash
dendrite reflex auto [file] [flags]
```

| Flag | Description |
| :--- | :--- |
| `--file, -f` | Go source file to cover |
| `--with-testcontainers` | Generate Testcontainers fixtures for detected dependencies |

### `dendrite reflex eval`

Measure Test Intelligence on the gold set and calibrate the REUSE threshold of every rung

```bash
dendrite reflex eval [flags]
```

| Flag | Description |
| :--- | :--- |
| `--generate-sample` | Gold rows each local chat model decomposes (0: all) |
| `--goldset` | Labelled steps, one JSON object per line (default: docs/specs/test-intel/goldset.jsonl) |
| `--max-usd` | Most to spend on paid models, in US dollars; paid models run only with this and --paid-sample |
| `--model` | More free local gateway models to measure in Stage 1 |
| `--offline` | Never use gateway models |
| `--out` | Directory of the report and the thresholds (default: the gold set's) |
| `--paid-sample` | Gold rows and pairs each paid stage measures; paid models run only with this and --max-usd |
| `--pairs` | Labelled step pairs that check the thresholds (default: cukereuse-pairs.jsonl beside the gold set) |
| `--repo` | Checkout of a gold set repository, name=path (default: this project and its synapse peers) |
| `--rung` | Rungs to measure (default: [local,gateway,degraded]) |
| `--sample` | Gold rows to bind on the free rungs (0: all) |
| `--state` | Directory of the journal (default: cache/testintel-eval in the Dendrite home) |
| `--timeout` | Longest wait for one model answer (default: 2m0s) |

```bash
dendrite test eval --goldset docs/specs/test-intel/goldset.jsonl --json
dendrite test eval --sample 20 --generate-sample 5 --offline --out /tmp/eval
dendrite test eval --rung gateway --paid-sample 30 --max-usd 0.05 --out /tmp/eval
dendrite test eval --rung degraded --repo rag-rs=../dendrite-rag-rs
```

### `dendrite reflex index`

Index the test helpers, specs and fixtures of this project and its synapse peers

```bash
dendrite reflex index [flags]
```

| Flag | Description |
| :--- | :--- |
| `--repos` | More projects to index, by path |

```bash
dendrite test index
dendrite test index --repos ../service,../web-app --json
```

### `dendrite reflex models`

Show which model serves each Test Intelligence capability: local, gateway, then degraded

```bash
dendrite reflex models [flags]
```

| Flag | Description |
| :--- | :--- |
| `--no-local` | Skip local models |
| `--offline` | Never use gateway models |

```bash
dendrite test models
dendrite test models --offline
dendrite test models --no-local --json
```

### `dendrite reflex plan`

Plan a test: break a description into steps and bind each to an existing helper or a new one

```bash
dendrite reflex plan <description> [flags]
```

| Flag | Description |
| :--- | :--- |
| `--comment` | Ticket to post the plan and its reuse rate on |
| `--lang` | Language of new helpers: go, rust or ts (default ts) |
| `--no-local` | Skip local models |
| `--offline` | Never use gateway models |
| `--root` | Project whose test helpers are searched (default: .) |

```bash
dendrite test plan --comment DEN-123 --lang go "an expired token is refused"
dendrite test plan "user logs in and sees the dashboard"
dendrite test plan --lang go --root ../service "create an order and list it"
dendrite test plan --offline --json "Given a user, when they log in, then they see the dashboard"
```

### `dendrite reflex run`

Run end-to-end tests with Playwright (--e2e) or a load test from a HAR with k6 (--load)

```bash
dendrite reflex run [specs...] [flags]
```

| Flag | Description |
| :--- | :--- |
| `--dir` | Project holding playwright.config (--e2e) or where the k6 files go (--load) (default: .) |
| `--duration` | Duration of --load (default: 10s) |
| `--e2e` | Run Playwright end-to-end specs |
| `--from-har` | HAR recording to replay with --load |
| `--load` | Run a k6 load test converted from --from-har |
| `--out` | Where --e2e writes its JSON result, relative to --dir (default: test-results/dendrite-e2e.json) |
| `--threshold` | k6 threshold as metric=expression, repeatable |
| `--trace` | Record a Playwright trace for every test |
| `--vus` | Virtual users for --load (default: 1) |

```bash
dendrite test run --e2e --dir ../web-app e2e/login.spec.ts
dendrite test run --load --from-har e2e.har --threshold 'http_req_duration=p(95)<500' --vus 5 --duration 30s
```

### `dendrite reflex ui`

Run the web UI browser journeys and a WebSocket telemetry burst test

```bash
dendrite reflex ui [flags]
```

| Flag | Description |
| :--- | :--- |
| `--base-url` | Cockpit URL (see 'cortex serve') (default: http://127.0.0.1:3456) |
| `--no-headless` | Show the browser |

## Examples

```bash
dendrite reflex auto pkg/env/detector.go
dendrite reflex auto --file pkg/env/detector.go --with-testcontainers
dendrite reflex ui --base-url http://127.0.0.1:3456
dendrite test models --offline
```
