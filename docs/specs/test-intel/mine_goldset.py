"""Mine the step->helper gold set (DEN-952b) with dendrite-core's extract.tests.

usage: python3 -I mine_goldset.py [--per-lang=N] <dendrite-core binary> <out.jsonl> <repo-name>=<path>:<lang>[,<lang>] ...

Only public repositories go into the committed gold set; rows mined from private ones stay local
(~/.dendrite/testintel/goldset-private.jsonl), where the evaluation reads them when present.

For every spec chunk, the step is its name or title, and the gold helper is the first non-assertion helper of
the same repo (helper, fixture, step_def, table_builder, page_object) that the spec's own lines call or take as
a fixture. A spec that calls none is labelled NONE (gold_symbol null): it inlines its logic.
"""
import json
import os
import random
import re
import subprocess
import sys

EXT = {"go": (".go",), "rust": (".rs",), "typescript": (".ts",), "tsx": (".tsx",)}
SKIP_DIRS = {"node_modules", "target", ".git", "dist", "coverage", "vendor", ".loom", ".dendrite", "dendrite-work"}
HELPER_KINDS = {"helper", "fixture", "step_def", "table_builder", "page_object"}
# Assertion helpers check results; a step reuses the helper that sets up or acts, not the one that asserts.
ASSERTION = re.compile(r"^(Contains|NotContains|Equal|Check|Build|Table|Expect\w*|Assert\w*|assert\w*|must\w*|Must\w*|check\w*)$")
# Test-support modules the extractor does not yet recognise (DCORE-38): their exported functions are helpers.
SUPPORT = re.compile(r"(harness|test[-_]?utils|testutils|test[-_]helpers|testing)", re.I)
EXPORT = re.compile(r"^export\s+(?:async\s+)?(?:function\s+(\w+)|const\s+(\w+)\s*=)", re.M)
PER_LANG = 60
SEED = 951


class Core:
    """dendrite-core over stdin/stdout, one JSON-RPC request per line."""

    def __init__(self, binary):
        self.p = subprocess.Popen([binary], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
        self.n = 0

    def extract(self, lang, source, path):
        self.n += 1
        req = {"jsonrpc": "2.0", "id": self.n, "method": "extract.tests", "params": {"lang": lang, "source": source, "path": path}}
        self.p.stdin.write(json.dumps(req) + "\n")
        self.p.stdin.flush()
        return json.loads(self.p.stdout.readline()).get("result", {}).get("chunks", [])


def files(root, langs):
    for dirpath, dirnames, filenames in os.walk(root):
        dirnames[:] = [d for d in dirnames if d not in SKIP_DIRS]
        for f in filenames:
            lang = next((l for l in langs if f.endswith(EXT[l]) and not f.endswith(".d.ts")), None)
            if lang:
                yield os.path.join(dirpath, f), lang


def support_helpers(rel, src):
    base = os.path.basename(rel)
    if not SUPPORT.search(base) or re.search(r"\.(spec|test)\.", base):
        return []
    return [{"symbol": a or b, "file": rel, "kind": "helper", "signature": ""} for a, b in EXPORT.findall(src)]


def read(path):
    try:
        return open(path, encoding="utf-8").read()
    except (UnicodeDecodeError, OSError):
        return None


def collect(core, root, langs):
    """Every chunk of the repo, and each file's lines."""
    chunks, sources = [], {}
    for path, lang in files(root, langs):
        rel, src = os.path.relpath(path, root), read(path)
        if src is None:
            continue
        found = core.extract(lang, src, rel)
        if lang in ("typescript", "tsx"):
            found += support_helpers(rel, src)
        if found:
            sources[rel] = src.splitlines()
            chunks.extend(found)
    return chunks, sources


def call_position(helper, spec, body):
    """Where the spec first calls the helper (or takes it as a fixture), or None."""
    sym = helper["symbol"]
    if sym == spec["symbol"]:
        return None
    m = re.search(r"\b" + re.escape(sym) + r"\s*[(<!]", body)
    if m:
        return m.start()
    if helper["kind"] == "fixture" and re.search(r"\b" + re.escape(sym) + r"\s*:", spec["signature"]):
        return 0
    return None


def gold_for(spec, body, helpers):
    """The helper the spec calls first; ties keep the order the extractor listed them in."""
    best = None
    for h in helpers:
        pos = call_position(h, spec, body)
        if pos is not None and (best is None or pos < best[0]):
            best = (pos, h)
    return best[1] if best else None


def humanize(name):
    name = re.sub(r"^(Test|Benchmark|Fuzz)_?", "", name)
    words = re.sub(r"([a-z0-9])([A-Z])", r"\1 \2", name).replace("_", " ")
    return " ".join(words.lower().split())


def row_for(repo, spec, gold):
    ts = spec["lang"] in ("typescript", "tsx")
    return {
        "step": spec["symbol"] if ts else humanize(spec["symbol"]),
        "lang": "ts" if ts else spec["lang"],
        "repo": repo,
        "gold_symbol": gold["symbol"] if gold else None,
        "gold_file": gold["file"] if gold else None,
        "source_file": spec["file"],
    }


def mine(core, repo, root, langs):
    chunks, sources = collect(core, root, langs)
    helpers = [c for c in chunks if c["kind"] in HELPER_KINDS and not ASSERTION.match(c["symbol"])]
    rows = []
    for spec in (c for c in chunks if c["kind"] == "spec"):
        body = "\n".join(sources[spec["file"]][spec["line_start"] - 1 : spec["line_end"]])
        row = row_for(repo, spec, gold_for(spec, body, helpers))
        if len(row["step"].split()) >= 2:
            rows.append(row)
    return rows


def sample(lang, rows, rng, per_lang):
    """per_lang rows of one language, at least a quarter NONE when there are that many."""
    bound = [r for r in rows if r["gold_symbol"]]
    none = [r for r in rows if not r["gold_symbol"]]
    rng.shuffle(bound)
    rng.shuffle(none)
    n_none = min(len(none), max(per_lang // 4, per_lang - len(bound)))
    take = bound[: per_lang - n_none] + none[:n_none]
    print(f"{lang}: {len(rows)} specs, {len(bound)} bound, {len(none)} NONE -> {len(take)}", file=sys.stderr)
    return take


def parse_spec(arg):
    """repo=path:lang[,lang] -> (repo, path, [langs])."""
    repo, rest = arg.split("=", 1)
    root, langs = rest.rsplit(":", 1)
    return repo, root, langs.split(",")


def main():
    args = sys.argv[1:]
    per_lang = PER_LANG
    if args and args[0].startswith("--per-lang="):
        per_lang = int(args.pop(0).split("=", 1)[1])
    binary, out, specs = args[0], args[1], args[2:]
    core, by_lang = Core(binary), {}
    for repo, root, langs in map(parse_spec, specs):
        for row in mine(core, repo, root, langs):
            by_lang.setdefault(row["lang"], []).append(row)
    rng = random.Random(SEED)
    picked = [r for lang, rows in sorted(by_lang.items()) for r in sample(lang, rows, rng, per_lang)]
    picked.sort(key=lambda r: (r["lang"], r["repo"], r["source_file"], r["step"]))
    with open(out, "w") as f:
        f.writelines(json.dumps(r, ensure_ascii=False) + "\n" for r in picked)
    print(f"{len(picked)} rows, {sum(1 for r in picked if not r['gold_symbol'])} NONE", file=sys.stderr)


if __name__ == "__main__":
    main()
