# Skills that Dendrite ships

`dendrite soma prepare` writes some skills into every project. When such a skill is held, a person can review its exact text once for all repositories. The approval is an entry in a list compiled into Dendrite (`pkg/immune/shipped.go`).

You still scan the skill before its first commit, like any other. A commit right after `soma prepare` is refused. What you no longer need is `immune allow`:

```bash
dendrite soma prepare
dendrite immune scan .agents/skills/dendrite-design   # -> hold, accepted by Dendrite's list, exit 0
git add .agents/skills/dendrite-design .claude/skills/dendrite-design
git commit -m "add the design skill"
```

One scan covers every copy with the same content. The other skills of `soma prepare` need a scan too.

- **An entry** holds the skill's name, the SHA-256 digest of its content, the accepted findings, the reason, and who approved it and when. The scan prints the reason, and the ledger keeps it with `"decision":"shipped"` and the accepted findings.
- **Anything else is held as before:** one changed character, CRLF line endings, an added file or link, another directory or skill name, or a finding that is not in the entry, for example from a newer scanner. A quarantined skill is never accepted, and neither is a score above 50 that `--hold-max` or the directive `immune.hold_max` turned into a held one.
- **The list changes only in a reviewed pull request.** No command, flag, environment variable, directive or file of a repository adds to it. `immune allow` writes only the ledger of your repository.
- **The gate asks the list again at each commit,** so a line in the ledger that only claims the approval clears nothing.
- **Scanned with an older Dendrite?** Then the ledger has no approval yet: scan again. A decision you recorded with `immune allow` stays valid.
- **`.gemini/skills` is not checked.** The hooks judge skills in `.claude/skills` and `.agents/skills` only.

The commands are in [`dendrite immune`](../cli/immune.md).
