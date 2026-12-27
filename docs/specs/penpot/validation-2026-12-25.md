# Live validation of the Penpot workflow, 2026-12-25

> Ticket DEN-836. A new `git init` project in a temporary directory, with its own Dendrite home, against the running Penpot 2.18.3, Plane, LiteLLM and Ollama. The binary was built from this branch with Test Intelligence (DEN-951) merged. The guide for the same flow is `docs/guides/penpot-design-workflow.md`.

All eight steps passed. Steps 1 to 7 ran on 2026-12-25. Step 8, working on the canvas through Penpot's own MCP server, ran on 2026-12-27 with the build of `main` at `fcf194b`.

| Step | Result | What was seen |
|---|---|---|
| 1. Connect and doctor | passed | `design doctor` first names the missing file (exit 1). After `design connect` and `soma prepare` it exits 0. Two warnings, both optional: `k6` and Penpot's interactive server |
| 2. A real MCP client | passed | the official Go SDK (v1.8.0) over stdio: 76 tools in the first list after 4.0 s, 8 `penpot_*` and 25 `playwright_*`. All eight Penpot tools were called; `penpot_export_svg` gives its documented error. Playwright opened the project's page and read it |
| 3. A board on a ticket | passed | `chronos context` shows 5 tokens, aliases resolved, and `Button (variant: ghost\|primary)`, also from the ticket's working copy |
| 4. Component, test plan, browser | passed, helper suggestions half right | see below |
| 5. A token changes in Penpot | passed | `color.primary` set to `#2244CC`: the ticket's drift comment names both values and the file. A second check adds no comment. After the token was put back the same comment says that no difference is left |
| 6. A prop changes and is merged | passed | with `penpot.sync` off, two merges wrote nothing. With it on, a real `git merge` put the new props into the annotation of both variants. In the whole file only the two annotations, `modifiedAt` and `revn` changed; the designer's text (`x`) and the variants stayed, and two other designs were identical. A second run wrote nothing |
| 7. The plan without models | passed | the addresses of LiteLLM, Ollama and llama.cpp pointed at a closed port for that process only. The plan came from `rule-splitter` and says `DEGRADED (generate)`. No helper was suggested |
| 8. Interactive Penpot | passed on 2026-12-27 | Penpot 2.18.3, `@penpot/mcp` 2.15.4, the plugin connected by a person in Chrome. Through `dendrite inter call official_penpot_execute_code`: the page was read, one 120 x 120 square (`#3366FF`) was drawn in `dendrite-scratch-sync`, Penpot's API returned it with that place, size and colour, the plugin read it back, and it was removed. Compared with the copy saved just before the drawing, only `modifiedAt` and `revn` (35 to 37) differ |

## Step 4 in detail

Two helpers were in the project before the plan: `openShop` and `expectBackgroundToken`. The description was written once and not changed: "the user opens the shop, sees a primary button with the label Save, and its background is the primary colour of the design". The steps came from `local-reason` (`hermes3:8b`).

| Step | Suggestion | Right? |
|---|---|---|
| opens the shop | reuse `openShop`, 1.00 | yes |
| sees a primary button with the label Save | new helper, 0.38 | yes, nothing fits |
| its background is the primary colour of the design | new helper, 0.80 | **no**: `expectBackgroundToken` does exactly this. It was the first candidate, below the cutoff of 0.9 of the degraded rung |

The plan ran degraded because the sidecar has no reranker by default (DEN-1107). The test failed before the component existed and passed after, in headless Chromium, through `dendrite test run --e2e`.

The drift check then found a mistake that was really made: the board uses the library colour `Brand/Accent`, and the code did not define it.

## Step 8 in detail

- The plugin warns that its server is meant for Penpot 2.15.4 and this one is 2.18.3. Drawing, reading and removing one rectangle worked; nothing else was tried with this pair of versions.
- Penpot saves canvas changes with a delay: the plugin saw the removal at once, the API about half a minute later. A read through the API (`penpot_*`, `chronos design check`) right after a change on the canvas can still see the old state.
- When the file was opened in the browser, one revision was added (34 to 35): layout data of one text and the `modifiedAt` of a component. Until then only names had been read, so this is probably Penpot's own work on opening; it was not proved.

## The drift check on 2026-12-27

`chronos design check` ran again with the same build and a real ticket. Against the real `dendrite-scratch` file it listed 8 missing tokens for an empty style sheet, no difference for matching code, and exactly one for one wrong colour; the file stayed at revision 16. Font weights and token names that collide were checked against a stand-in server only, because the real file has none.

## Found

| What | Where it goes |
|---|---|
| Without a model, a check is written twice into the text that is searched ("its background is ... its background is ...") | DEN-1133 |
| No guide said how to start Penpot's own MCP server, although the doctor pointed to one | fixed, `docs/guides/mcp-upstreams.md` |
| Penpot opened at `127.0.0.1:9000` fails with a CORS error | fixed, `docs/guides/mcp-upstreams.md` names `localhost` |
| In a new copy of a repository `chronos design check` says that a ticket links no design, although the ticket's comment has the link | the ticket "Design check and context: notice the Penpot link on the ticket" (Plane number 1024) |
| In a new project every generated skill is refused at the first commit until it is scanned; `dendrite-design` then needs a person | DEN-1131, now in the guide |
| One `playwright_browser_close` took 30 s, while the machine had a load average above 200. Repeated at a load of 15: 0.2 to 1.0 s, with dendrite and without it | nothing to fix |

## Afterwards

`dendrite-scratch-sync` was put back: compared with the start, only `revn` (30, then 34) and `modifiedAt` differ. After step 8 it is at revision 37. `dendrite-scratch` and `dendrite-scratch-hub` kept their content. The throwaway ticket DEN-1132 is cancelled. The first commit of the scratch project was made with the ticket guard off, because the guard refuses commits on `main` and an empty repository has no other branch; everything later ran with it on.
