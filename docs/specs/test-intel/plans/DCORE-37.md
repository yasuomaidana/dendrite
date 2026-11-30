# DCORE-37 plan: Tree-sitter test-helper extractor (Opus fixes the contract, Sonnet implements)
Refinement: this is the start of the longest chain, so do it first. Use Tree-sitter queries (`.scm` files), not hand-written walkers: one query file per language keeps each Rust file under 500 LOC and adds no duplication.

- [ ] Contract first: `proto/test_extract.json` with `TestChunk{symbol, kind(fixture|step_def|helper|page_object|spec|table_builder), signature, doc, import_path, file, line_start, line_end, lang, namespace(test_helpers|test_specs|e2e_fixtures)}`, plus a golden test
- [ ] `queries/rust_tests.scm`: `#[fixture]`, `#[rstest]`, `#[given|when|then]`, `pub fn` in `tests/common/**`
- [ ] `queries/go_tests.scm`: funcs whose body starts with `t.Helper()`, funcs returning `[]struct{...}` in `_test.go`, exported funcs in `*/testkit/**`
- [ ] `queries/ts_tests.scm`: `test.extend({...})` fixtures, classes with a `readonly page: Page` field (POM), exported functions in `**/helpers/**` or `*.helper.ts`; `*.spec.ts` → `test_specs`
- [ ] `src/test_extract/mod.rs`: run the query → `TestChunk`, breadcrumb = module path; classify kind with a match table
- [ ] rstest `#[case]` fixtures: one small source snippet per language × kind, asserting the chunk fields
- [ ] Expose it over the existing JSON-RPC as `extract.tests`; `cargo nextest run` + quality gate
