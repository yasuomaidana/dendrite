# DMCP-41 plan: synapse-test MCP endpoint (AGY flash)
Refinement: the hub only spawns and proxies the pinned upstream MCP servers. No test logic and no LLM.

- [ ] Pin versions in a manifest: `@playwright/mcp@<ver>` (npx), `k6` with the `x mcp` subcommand at `<ver>`, optional `har-to-k6@<ver>`
- [ ] Register the `synapse-test` scope: child servers `playwright` (args `--headless --snapshot-mode none --output-dir <lease-dir>`) and `k6` (`k6 x mcp`)
- [ ] Opt-in flag `snapshots=true` to drop `--snapshot-mode none` for targeted inspection
- [ ] Lease: one browser per working copy; emit ACP test-lease acquire/release events; reject a second concurrent lease for the same copy
- [ ] Run-time cap for k6 runs (default 5 min) enforced by the hub
- [ ] Integration test: a local static HTTP server; Playwright `browser_navigate` and a 10 s k6 smoke against it
- [ ] Document `upgrade-check`: the command that compares pinned with latest versions
