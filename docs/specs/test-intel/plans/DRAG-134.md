# DRAG-134 plan: test namespaces + hybrid recall + rerank (Opus designs the ranking, Sonnet implements)
Refinement: three layers, each behind a cargo feature or with a runtime fallback, so the crate builds and works without fastembed.

- [ ] Contract `proto/test_rag.json`: `test_rag.index{chunks[]}`, `test_rag.bind{steps[{id,text,lang?}], top_k=25, thresholds{reuse}}` → `{results[{step_id, normalized_hash, candidates[...], decision, confidence}], embedder_used, reranker_used, degraded}`, plus a golden test
- [ ] `normalize.rs`: strip leading Given/When/Then/And/But (case-insensitive), lowercase, collapse whitespace → BLAKE3 hash. rstest cases from cukereuse examples
- [ ] `tokenize_code.rs`: split camelCase, PascalCase, snake_case and kebab-case plus digits; feed both the identifier parts and the whole identifier to BM25
- [ ] Namespaces: reuse the existing store with a `namespace` column/prefix; no new store
- [ ] `cascade.rs`: exact hash hit → Levenshtein ≥ 0.9 over the normalized step and the helper's doc/name → otherwise hybrid
- [ ] `embed.rs` (feature `fastembed`): `TextEmbedding::try_new(InitOptions::new(JinaEmbeddingsV2BaseCode).with_cache_dir(env FASTEMBED_CACHE_DIR))`; fallback order fastembed → candle → gateway URL (when given) → none
- [ ] `fuse.rs`: reuse the existing RRF(k=60)
- [ ] `rerank.rs` (feature `fastembed`): `TextRerank` BGERerankerV2M3 over the top_k, `"{step}" ⟷ "{signature}\n{doc}"`; missing → skip and set `degraded`
- [ ] Decision: `rerank_score >= thresholds.reuse` → REUSE, else CREATE_NEW; the caller passes thresholds (per rung)
- [ ] Bench `benches/bind.rs` (10 steps, top 25) → record p50; `cargo nextest run` with `--no-default-features` and with `--features fastembed`
