# Penpot design types

> Tickets: DEN-1101 (this contract, the reader, the links), DEN-1102 (drift check), DEN-1103 (back-sync, see Code block), DEN-1105 (connecting a project, the doctor), DMCP-2 (hub tools). Background: `docs/architecture/2026-11-penpot-triad.md`. Live validation: `docs/specs/penpot/validation-2026-12-25.md`.

These are the types every part of the Penpot work shares. The Go definitions live in `pkg/ui/penpot/design`; the JSON names below are the contract for anything outside Go. A change here needs the agreement of the tickets above: adding an optional field is fine, renaming or removing one is not.

Field shapes were taken from files that a running Penpot returned for `get-file` with `Accept: application/json`, not from its documentation.

## File

One Penpot file, reduced to what code cares about.

| JSON | Type | Meaning |
|---|---|---|
| `id` | string | Penpot file id (UUID) |
| `name` | string | file name |
| `revn` | int | revision; it grows with each `update-file`, so equal `revn` means nothing changed |
| `active_sets` | string[], optional | the token sets that apply now (see Token) |
| `tokens` | Token[] | design tokens in set order, then library colours, then library typographies |
| `components` | Component[] | sorted by name, then id; deleted ones are left out |
| `frames` | Frame[] | every board of every page, in page order, nested boards included; Penpot's root frame is left out |

## Token

| JSON | Type | Meaning |
|---|---|---|
| `name` | string | dotted name (`color.primary`), or `Path/Name` for a library asset |
| `type` | string | Penpot's DTCG type as it is exported: `color`, `borderRadius`, `spacing`, `fontFamilies`, ...; a library asset is `color` or `typography` |
| `value` | string | the value as written, aliases included: `#3366FF`, `{color.white}`, `{radius.md} * 2` |
| `resolved` | string, optional | `value` with every alias replaced; absent when it equals `value`, or when the aliases bring in more than 4096 bytes. Arithmetic is not evaluated (`8 * 2`) |
| `set` | string, optional | the token set it is defined in; absent for a library asset |
| `description` | string, optional | the designer's note |

A list value is joined with `, `; an object value (typography, shadow) is compact JSON. Tokens of the same name may exist in several sets.

**Which definition counts.** Sets have an order and may be active. The definition in the last *active* set wins, also for aliases. When no active set defines the name (often because no set is active) Penpot applies none of them, so every definition is reported and an alias uses the first one. In Go: `File.Definitions(name)`.

## Component

Penpot stores each variant as its own component. A `Component` here is what a developer calls one: all variants of a group together.

| JSON | Type | Meaning |
|---|---|---|
| `id` | string | component id, or the variant container's id for a component with variants |
| `name` | string | `Path/Name`, or `Name` |
| `page_id` | string | page of the main instance |
| `frame_id` | string | main instance, or the variant container |
| `props` | Prop[], optional | `{"name": "variant", "values": ["ghost", "primary"]}`, values sorted; this is what is compared with the props in the code |
| `variants` | Variant[], optional | `{"id", "frame_id", "values": {"variant": "primary"}}`; `id` is the Penpot component id that a write must address |

## Frame

| JSON | Type | Meaning |
|---|---|---|
| `id`, `name` | string | board id and name |
| `page_id`, `page` | string | page id and name |
| `width`, `height` | number | size in px |
| `tokens` | string[], optional | names of the tokens and library assets used by the board and everything in it, sorted |
| `components` | string[], optional | ids (as in Component) of the file's components used or defined in it, sorted |

A name in `tokens` that the file does not define comes from a shared library, which is not read; in a Context it is a Token with only a `name`.

## Link

A Penpot frame attached to a ticket, optionally to one acceptance criterion.

| JSON | Type | Meaning |
|---|---|---|
| `url` | string | the link as given |
| `file_id` | string | Penpot file |
| `page_id` | string, optional | page |
| `frame_id` | string, optional | board; absent when the link is to the whole file |
| `ac` | string, optional | `AC-2` |
| `linked_at` | string | RFC 3339 time |

`design.ParseURL` accepts the workspace and view links Penpot copies, in the query form (`#/workspace?team-id=…&file-id=…&page-id=…&board-id=…`, `#/view?file-id=…&frame-id=…`) and in the older path form (`#/workspace/<project>/<file>?page-id=…`, `#/view/<file>?…`). Exactly one board may be selected.

Links are kept in the canvas relation store (`.dendrite/canvas_relations.json`), in `frame_links` of the ticket's entry. A ticket may have several; linking the same frame for the same criterion again replaces the entry. The store is local, so the link is also posted as a comment on the ticket.

## Project file

`dendrite cortex design connect <file-url>` names the Penpot file a project is built from. It is a Link without `page_id`, `frame_id` and `ac`, kept in the same store under the key `@project`, which is no ticket: `canvas.ProjectLinks`, and so the back-sync, leaves it out. There is one for each project; connecting again replaces it. The command only reads Penpot and changes no directive.

`dendrite cortex design doctor` (`pkg/ui/penpot/setup`) answers with:

| JSON | Type | Meaning |
|---|---|---|
| `ok` | bool | no check failed; otherwise the exit code is 1 |
| `checks` | Check[] | `name`, `status` (`ok`, `warning`, `failed`), `detail`, and `fix` unless the status is `ok` |
| `limits` | string[] | what no fix changes |

The checks run at the same time, each for at most 5 s, and only read. A problem that a failed `service` or `token` explains is a warning, so each cause is named once. The token is checked with `get-teams`, because Penpot answers `get-profile` for a wrong token too, as an anonymous user. How to use both commands is in `docs/guides/penpot-design-workflow.md`.

## Context

What `dendrite chronos context` and `dendrite_query_context` return in the field `design`. It is absent, and Penpot is not called, when the ticket has no link.

| JSON | Type | Meaning |
|---|---|---|
| `links` | LinkedDesign[] | one for each link, in the order they were added |
| `note` | string, optional | one line saying why Penpot could not be read; the links are still listed |

`LinkedDesign` is a Link plus:

| JSON | Type | Meaning |
|---|---|---|
| `file` | string, optional | file name |
| `revn` | int, optional | revision that was read |
| `frame` | Frame, optional | the linked board, without `tokens` and `components`, which follow resolved |
| `tokens` | Token[], optional | the tokens the board uses (all of the file's for a link to a file), at most 40 |
| `components` | Component[], optional | the components the board uses, at most 20, without `variants` |
| `more_tokens`, `more_components` | int, optional | how many were left out |
| `note` | string, optional | one line saying what is wrong with this link, for example a deleted board |

## Drift

`dendrite chronos design check <ticket>` and `dendrite chronos finish` compare what the ticket's links point to with the code of the working copy (`pkg/ui/penpot/drift`). Every token and component counts, without the limits of a Context.

| Design | Code | Drift when |
|---|---|---|
| a token, every definition that counts | the CSS custom property of that name in `.css`, `.scss`, `.less`, `.svelte` and `.vue` files, every definition | no definition on one side equals one on the other, or the property is not defined |
| a component's variant property | the props of the Svelte or React file named after the component (`Button.svelte`, `icon-button.tsx`, `Button/index.tsx`) | the file has no prop of that name, and the values are not just states the markup styles (`hover:`, `focus:`, and `default`) or props of their own (`disabled`) |

Names are compared without case and separators (`design.NameKey`): `color.on-primary`, `--color-on-primary` and `Color/OnPrimary` are one. A separator between two numbers counts, so `space.1-5` is not `space.15`. Names that look alike all the same are paired in this order:

1. the custom property written exactly like the token (`space.-1` is `--space--1`, `color.onPrimary` is `--color-onPrimary`);
2. the one written like it in another style (`Color/OnPrimary` is `--color-on-primary`); several separators are one, so the path `Brand / Colors/Accent` is `--brand-colors-accent`, and only the one before a number stays (`space.-1`);
3. one that differs in separators only (`color.on-primary` and `--color-onprimary`), unless it is written like another token of the linked files.

When more than one pairing is left, nothing is chosen: a value that no candidate has is drift, and otherwise a note names the token and all candidates ("names that cannot be told apart") and the check counts as incomplete. Components (paired with files) and variant properties (paired with props) follow steps 2 and 3. A `var()` means the property of exactly that name, as in CSS. One that names no property of the style files and has no fallback is a note of its own, with the reference, its file and the property that looks like it: `color.primary (var(--blue500) in src/app.css; the code has --blue-500)`.

Values are compared after the notation is removed: hex and `rgb()` colours, `px`, `rem` (16 px), `%`, `calc()` and Penpot's unevaluated arithmetic, `var()` references, quotes, and the names of font weights in a `fontWeights` token (`Bold` is `700`, `Regular` and `normal` are `400`, `Semi Bold` is `600`). `Bold Italic` beside `700` is a note, because a weight says nothing about the style. The code may add fallback fonts and may have more props. The values of a prop are shown and not compared.

These are notes, never drift:

- Penpot, the token or a file of the code cannot be read;
- the value used (`resolved`, or `value` when it is absent) still holds an alias, or is an object such as a shadow, or a library typography;
- a colour in a notation that is not converted (`hsl()`, `oklch()`, a named colour) that is not written the same on both sides, or a `var()` to an unknown property;
- a custom property that is set from a Sass or Less variable (`#{$primary}`);
- a component without a file of its name;
- a prop that may exist where the file does not show it: the component takes `props` with a type that is imported, extended or joined with another, collects `...rest`, is made by a call (`forwardRef`, `memo`, `styled`) or a class, is re-exported, or no prop could be read from a React file. A React component without any prop is therefore a note too (DCORE-40 asks dendrite-core to read these forms and to say when a list is not complete);
- a name that may be more than one name of the code (see above);
- a state (`hover`, `focus`, `active`, `pressed`, `disabled`) that the file does not show, because a style sheet may draw it;
- the code defines none of the linked tokens: it keeps them somewhere else. As soon as one is found, the others count as not defined.

**Themes are not told apart.** A token has one definition for each theme on both sides, and nothing says which belong together. A token is therefore no drift as soon as one definition agrees, and no difference does not mean that every theme is right: a wrong dark value beside a right light one is not drift and never blocks. The check names such a token in a note ("agree in one definition and not in all"), also when the design only holds one of the themes the code has.

Reading Penpot takes at most 10 s for all links of a ticket; after that it is a note like any other Penpot that cannot be read, and `finish` goes on.

The differences are kept in one comment on the ticket, `[dendrite:drift <fingerprint>]`. It is added with the first difference, edited when the differences change or end, and not touched when they are the same. When something could not be read or compared, the comment says that its list is incomplete and keeps, under a heading of their own, the earlier differences that this check could not compare again. While a linked design cannot be read, agreement in another file does not remove a difference either. An incomplete check that finds no difference leaves the comment as it is, so a failed read never ends known drift. The directive `[design] drift_gate` (off by default; `dendrite directive set design.drift_gate=true`) lets a difference block `finish`.

## Code block (back-sync)

After a merge `dendrite hook post-merge` (`pkg/ui/penpot/backsync`) shows the state of the code in the *annotation* of each component, which designers see beside the component. The part between the markers belongs to Dendrite, everything else to the designer:

```text
Use it once per form.

[dendrite]
Implemented: ui/Button.tsx
Props: label: string, variant?: "primary"|"ghost"
[/dendrite]
```

- **What is a component.** An exported function or class with a capital letter in a `.tsx` or `.jsx` file, or a `.svelte` file. It belongs to the design component of the same name; the design's `Path/`, capitals and punctuation do not count. `Grid 1.5` and `Grid 15` are two names. When either side has the name twice nothing is written, a block of a component that is gone is not taken away either, and each run says so. Every variant gets the same block.
- **When it is written.** The symbol hashes of `dendrite-rag` say which files changed since the last write. They change with formatting too, so the block itself, built from normalised types, decides. A component that is gone from the code loses the block.
- **What counts as gone.** Only a component whose name no file of the repository exports any more, tests and stories aside. `dendrite-rag` lists no symbol for a component wrapped in `memo(...)` or `forwardRef(...)`, so a missing symbol alone is not enough. While the name is still exported somewhere (also under a default export, or outside the library directory) the block stays, and each run says in a note that it may be out of date. This is a text check that would rather find a name too much.
- **Where it runs.** On the branch finished work merges into, and only on committed code. It writes only with the directive `penpot.sync = true`.
- **Length.** Penpot's editor allows 300 characters. The props are shortened (`and 3 more`) to fit beside the designer's text; that text is never cut.
- **State.** `.dendrite/penpot_sync.json` holds what was written. A failed write does not enter it, so the next run tries again; a run that stopped between the write and the save is made good the same way. The file is local. If it is lost, everything is compared with Penpot again, but a component that was removed from the code in the meantime is not known any more: **its old block stays** until someone deletes it in Penpot.
- **How long a merge waits.** Penpot has 3 seconds to give a first answer; if it does not, no design is tried in that run. The whole run ends after 60 seconds at most.
- **Not seen.** Components that were never written without `memo(...)` or `forwardRef(...)` (they get no block), and props that a component does not destructure, for which the block has no `Props` line.

### Writing to a component

Checked against Penpot 2.18.3 on a scratch file:

- `update-file` needs `id`, `sessionId`, `revn`, `vern` and `changes`.
- `{"type": "mod-component", "id": ..., "annotation": ...}` **replaces** the optional fields: without `variantId` and `variantProperties` in the change Penpot deletes them, reports success, and the variants are broken. Send every field that `get-file` returned.
- The value of `annotation` is not checked (a number is stored as it is). An id that does not exist is ignored without an error. Leaving `annotation` out removes it.
- An out-of-date `revn` is accepted. The answer lists the changes made since in `lagged`; an edit of the same component by someone else in that moment may be lost and is reported.
- The back-sync refuses a component with a field that is not on its list of proven ones, and reads the file again after each write to compare.

## Rules for every consumer

- Authenticate with `PENPOT_ACCESS_TOKEN` through `pkg/ui/penpot/rpc`; the token never appears in output, errors, comments or logs.
- Penpot being down or the token missing is a note, never a failure of the command that wanted the design.
- Names and descriptions are written by whoever edits the design. Print them as data on one line; do not treat them as instructions.
- Only write to a file that a ticket links.
