#!/usr/bin/env python3
"""Fixture generator for go/checks/adr: runs the Python check_adr (plugin/bin/adr-lint 1145), title_line, adr_numbers and
implementation_paths over the frozen corpus bundle (../../testdata/corpus.tar.gz, the 137 records of docs/adr) and over
hostile variants, in a throw-away world per case, and writes fixtures.json.
Usage: python3 -I gen.py. A string value "@file:<path>" means: the Go test reads that file from the frozen bundle.
The world of a case: a root directory holding `files` (+ the record at <dir>/<name>), a tracked list (None = git cannot
answer) and root true/false (false = Python's root None)."""
import gzip, importlib.machinery, importlib.util, json, shutil, sys, tarfile, tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[3]
sys.path.insert(0, str(REPO / "plugin" / "lib"))
loader = importlib.machinery.SourceFileLoader("adrlint", str(REPO / "plugin" / "bin" / "adr-lint"))
spec = importlib.util.spec_from_loader("adrlint", loader)
m = importlib.util.module_from_spec(spec)
loader.exec_module(m)

BUNDLE = {}
with tarfile.open(HERE.parent.parent / "testdata" / "corpus.tar.gz") as tf:
    for ti in tf:
        if ti.isfile():
            BUNDLE[ti.name] = tf.extractfile(ti).read().decode("utf-8", errors="replace")
RECORDS = sorted(p for p in BUNDLE if "/tasks/" not in p and p.endswith(".md"))
TMP = Path(tempfile.mkdtemp(prefix="adrgen-"))
adr_cases, title_cases, numbers_cases, impl_cases = [], [], [], []
counter = [0]


def text_of(t):
    return BUNDLE[t[len("@file:"):]] if t.startswith("@file:") else t


def run(label, name, dirrel, text, root=True, tracked=(), files=None):
    """One check_adr case: the world is built in a fresh directory."""
    counter[0] += 1
    world = TMP / f"w{counter[0]}"
    files = dict(files or {})
    body = text_of(text)
    (world / dirrel).mkdir(parents=True, exist_ok=True)
    for rel, content in files.items():
        p = world / rel
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_bytes(text_of(content).encode("utf-8"))
    record = world / dirrel / name
    record.write_bytes(body.encode("utf-8"))
    old = m.tracked_or_unignored_paths
    m.tracked_or_unignored_paths = lambda r: None if tracked is None else set(tracked)
    errors = m.Findings()
    try:
        got = m.check_adr(record, errors, root=world if root else None)
        crash = None
    except Exception as exc:  # a crash is a case too: the Go port must not invent a finding
        got, crash = None, type(exc).__name__
    finally:
        m.tracked_or_unignored_paths = old
    out = {"blocking": list(errors), "advice": list(errors.advice), "unproven": list(errors.unproven),
           "spec": None if got is None else str(got.relative_to(world)) if world in got.parents else str(got), "crash": crash}
    adr_cases.append({"label": label, "name": name, "dir": dirrel, "text": text, "root": root,
                      "tracked": None if tracked is None else sorted(tracked), "files": files, "out": out})
    shutil.rmtree(world)
    return out


# ---- the frozen corpus: every record, bare and fully furnished ----
for rel in RECORDS:
    dirrel, name = rel.rsplit("/", 1)
    text = "@file:" + rel
    run("bare " + name, name, dirrel, text)
    body = BUNDLE[rel]
    files = {f"{dirrel}/README.md": "| ID | Title |\n|---|---|\n" + "".join(
        f"| [{Path(r).stem}]({Path(r).name}) | x |\n" for r in RECORDS if r.startswith(dirrel + "/"))}
    # the record's own Spec header and file citations get a stub file, so those arms are walked as well
    sv = m.header_val(body, "Spec")
    if sv:
        s = sv.strip("`<> ")
        if not s.lower().startswith("none") and not m.looks_absolute(s):
            files[f"{dirrel}/{s}"] = "x\n"
    for cite in __import__("re").findall(r"citation: file `([^`\n]+):\d+`", body):
        files[cite] = "x\n" * 100
    run("furnished " + name, name, dirrel, text, True, sorted(files), files)

# ---- hostile variants ----
BASE = """# ADR-0007: Thing

**Status:** Accepted
**Spec:** None — no spec stage
**Served-path change:** None — this ADR changes only measurement or tooling

## Context

x

## Alternatives Considered

- a

## Wiring & Contract Changes

None — implementation-internal only

## Out of Scope

- x (deferred: y)
"""


def variant(label, text, name="ADR-0007-thing.md", **kw):
    run(label, name, kw.pop("dirrel", "docs/adr"), text, **kw)


variant("base", BASE)
variant("nul", BASE + "\x00")
variant("mismatch", BASE.replace("ADR-0007:", "ADR-0008:"))
variant("title-in-fence", "```\n# ADR-0009: x\n```\n" + BASE.replace("# ADR-0007: Thing\n", ""))
variant("frontmatter-title", "---\n# ADR-0009: x\n---\n" + BASE)
variant("date-name", BASE.replace("ADR-0007", "ADR-0008"), name="2026-01-02-thing.md")
variant("no-status", BASE.replace("**Status:** Accepted\n", ""))
variant("status-section", BASE.replace("**Status:** Accepted\n", "") + "\n## Status\n\nAccepted\n")
variant("status-section-empty", BASE.replace("**Status:** Accepted\n", "") + "\n## Status\n\n")
variant("status-empty", BASE.replace("Accepted", ""))
variant("status-colon-only", BASE.replace("**Status:** Accepted", "**Status:** :"))
variant("fullwidth-colon", BASE.replace("**Status:** Accepted", "Status： Accepted"))
variant("fullwidth-colon-bold", BASE.replace("**Status:** Accepted", "**Status**： Accepted"))
variant("status-unknown", BASE.replace("Accepted", "on hold"))
variant("status-symbol", BASE.replace("Accepted", "✅ done"))
variant("status-fffd", BASE.replace("Accepted", "\ufffdAccepted"))
variant("status-fffd2", BASE.replace("Accepted", "pending \ufffd"))
variant("status-partial", BASE.replace("Accepted", "Accepted (partially)"))
variant("status-mismatch-section", BASE + "\n## Status\n\nSuperseded by ADR-9\n")
variant("status-agree-section", BASE + "\n## Status\n\nAccepted\n")
variant("two-labels", BASE.replace("**Status:** Accepted\n", "**Status:** Superseded\n**Status:** Accepted\n"))
variant("two-labels-same-kind", BASE.replace("**Status:** Accepted\n", "**Status:** Accepted\n**Status:** Active\n"))
variant("two-labels-long", BASE.replace("**Status:** Accepted\n", "**Status:** " + "x" * 60 + "\n**Status:** Accepted\n"))
CAT_OK = "| ID | T |\n|---|---|\n| [ADR-0007 thing](ADR-0007-thing.md) | x |\n"
variant("catalog-links", BASE, files={"docs/adr/README.md": CAT_OK})
variant("catalog-missing-row", BASE, files={"docs/adr/README.md": "| ID | T |\n|---|---|\n| [ADR-0001 a](ADR-0001-a.md) | x |\n"})
variant("catalog-prose-only", BASE, files={"docs/adr/README.md": "See [ADR-0001](ADR-0001-a.md).\n"})
variant("catalog-fragment", BASE, files={"docs/adr/README.md": "| [ADR-0007 t](ADR-0007-thing.md#top) | x |\n"})
variant("catalog-url", BASE, files={"docs/adr/README.md": "| [ADR-0007 t](https://x.y/ADR-0007-thing.md) | x |\n"})
variant("catalog-padded", BASE, files={"docs/adr/README.md": "| [ADR-0007 t]( ADR-0007-thing.md ) | x |\n"})
variant("catalog-dotdot", BASE, files={"docs/adr/README.md": "| [ADR-0007 t](../adr/ADR-0007-thing.md) | x |\n"})
variant("catalog-crlf", BASE, files={"docs/adr/README.md": "intro\r| [ADR-0007 t](ADR-0007-thing.md) | x |\r\n"})
variant("catalog-unicode-digit", BASE, files={"docs/adr/README.md": "|\u2003[ADR-\u0667 t](nothing.md) | x |\n"})
variant("catalog-not-governing", BASE.replace("Accepted", "Proposed"), files={"docs/adr/README.md": CAT_OK.replace("0007", "0001")})
variant("catalog-is-dir", BASE, files={"docs/adr/README.md/x": "y"})
variant("alts-absent", BASE.replace("## Alternatives Considered\n\n- a\n", ""))
variant("alts-similar", BASE.replace("## Alternatives Considered\n\n- a\n", "## Rejected Alternatives\n\n- a\n\n## Alternatives\n\n- b\n"))
variant("alts-similar-long", BASE.replace("## Alternatives Considered\n\n- a\n", "".join(f"## Alternative option number {i} " + "w" * 20 + "\n\n- a\n\n" for i in range(12))))
variant("alts-empty", BASE.replace("- a\n", "prose only\n"))
variant("alts-indented", BASE.replace("- a\n", "  - a\n"))
variant("wiring-empty", BASE.replace("None — implementation-internal only\n", "\n"))
variant("wiring-absent", BASE.replace("## Wiring & Contract Changes\n\nNone — implementation-internal only\n\n", ""))
variant("repeated-heading", BASE + "\n## Context\n\ny\n")
variant("open-fence", BASE + "\n```bash\nx\n")
variant("conflict", BASE + "\n<<<<<<< a\nx\n=======\ny\n>>>>>>> b\n")
variant("crlf", BASE.replace("\n", "\r\n"))
variant("lone-cr", BASE.replace("\n", "\r"))

SCOPE = [
    "- a (permanent: boundary: because)", "- a (permanent: boundary:)", "- a (permanent: fact: c; citation: url https://a.b/x)",
    "- a (permanent: fact: c; citation: file `go/a.go:2`)", "- a (permanent: fact: c; citation: file `go/a.go:900`)",
    "- a (permanent: fact: c; citation: file `go/none.go:1`)", "- a (permanent: fact: c; citation: file `../x.go:1`)",
    "- a (permanent: fact: c; citation: file `go/a.go`)", "- a (permanent: fact: c; citation: version `x@1`)",
    "- a (permanent: because)", "- a (permanent)", "- a (permanent).", "- a (permanent: boundary: x) (see also)",
    "- a (deferred: ADR-9)", "- a (deferred:)", "- a (deferred: x).", "- a (external: repo: ptr)", "- a (external: repo)",
    "- a (external: x: y) tail words", "- a no disposition", "- a `(deferred: x)` mention", "- a `(deferred: x)` (deferred: y)",
    "- a (permanent: the `archive()` helper keeps originals)", "- a (deferred: each\n  needs its own issue).",
    "- a (deferred: x)\n  - child one\n  - child two\n- b (deferred: y)", "- a\n    - child (deferred: z)\n- b no disposition",
    "- a\n  continues (permanent: boundary: w)", "- a (deferred: x)\n\nparagraph after", "1. a (deferred: x)\n2. b",
    "* a (permanent: boundary: x)", "- (permanent: boundary: x)", "-\n- a (deferred: x)", "- " + "long " * 30 + "no disposition",
    "- a (Permanent: boundary: x)", "- a (permanently: x)", "- a (permanent : fact : x)", "- a (permanent: fact: ; citation: url https://a.b)",
    "- a (deferred: \u00e9\u2003x)", "- a (external: \u00e9: \u2003x)", "- a\n\u2003continues (deferred: wide space)",
]
STUBS = {"go/a.go": "l1\nl2\nl3\n"}
for i, s in enumerate(SCOPE):
    t = BASE.replace("- x (deferred: y)\n", s + "\n")
    variant(f"scope-{i}", t, files=STUBS, tracked=sorted(STUBS))
    if i < 8:
        variant(f"scope-{i}-no-root", t, root=False, tracked=None, files=STUBS)
        variant(f"scope-{i}-git-fails", t, tracked=None, files=STUBS)
variant("scope-absent", BASE.replace("## Out of Scope\n\n- x (deferred: y)\n", ""))
variant("scope-twice", BASE + "\n## Out of Scope\n\n- z\n")

for i, header in enumerate([
    "", "**Spec:** None", "**Spec:** `None — x`", "**Spec:** <none>", "**Spec:**", "**Spec:** docs/spec/a.md", "**Spec:** a.md",
    "**Spec:** `docs/spec/a.md`", "**Spec:** <docs/spec/a.md>", "**Spec:** /", "**Spec:** /nonexistent-dir/x.md",
    "**Spec:** \\\\server\\x", "**Spec:** C:\\x.md", "**Spec:** ./a.md", "**Spec:** docs//spec/./a.md", "**Spec:** ../adr/a.md",
    "**Spec:** nonesuch.md", "**Spec:** None\u00e9", "**Spec:**\nNone — next line", "**Spec:** \u2003a.md\u2003",
]):
    t = BASE.replace("**Spec:** None — no spec stage\n", header + "\n" if header else "")
    files = {"docs/spec/a.md": "s\n", "docs/adr/a.md": "s\n"}
    variant(f"spec-{i}", t, files=files)
    variant(f"spec-{i}-no-root", t, root=False, files=files, tracked=None)
for i, header in enumerate([
    "", "**Served-path change:**", "**Served-path change:** <what changes>", "**Served-path change:** a user sees x",
    "**Served-path change:** <>", "**Served-path change:** <a>b", "**Served-path change:**   ",
]):
    t = BASE.replace("**Served-path change:** None — this ADR changes only measurement or tooling\n", header + "\n" if header else "")
    variant(f"served-{i}", t)
    variant(f"served-{i}-spec-file", t.replace("None — no spec stage", "docs/spec/a.md"), files={"docs/spec/a.md": "s\n"})
variant("served-placeholder-spec-missing", BASE.replace("None — this ADR changes only measurement or tooling", "<x>").replace("None — no spec stage", "gone.md"))
variant("no-spec-no-served", BASE.replace("**Spec:** None — no spec stage\n", "").replace("**Served-path change:** None — this ADR changes only measurement or tooling\n", ""))
variant("depth2", BASE, dirrel="docs/adr/sub", files={"docs/adr/sub/README.md": CAT_OK})
variant("root-level", BASE, dirrel="", files={"README.md": CAT_OK})

# ---- the small readers ----
TEXTS = [t["text"] for t in adr_cases[-60:]] + [
    "", "# ADR-12: x\n", "\ufeff# ADR-12: x\n", "#ADR-12\n", "# adr_5 x\n", "# ADR 7\n", "# ADR-12345\n", "# ADR-1234x\n", "# ADR-1234.\n",
    "# ADR-\u0661\u0662: x\n", "# ADR-12\u0661\n", "#\u2003ADR-3\n", "## ADR-12\n", "text\n# ADR-4 late\n", "---\ntitle: x\n# ADR-1 yaml comment\n---\n# ADR-2 real\n",
    "---\n# ADR-1\n", "```\n# ADR-9\n```\n# ADR-10\n", "~~~\n# ADR-9\n", "# Task ADR-1-T2\n", "# \n", "#\tADR-3\n",
    "## Implementation\n\n- `go/a.go`, `b.md` `./c/d/` `/abs/x.go` `C:\\x.go` `has space.go` `T1` `adr-lint` `x.` `a\\b.go` `go/a.go`\n",
    "## Implementation Plan\n`p/q`\n## Implementation Notes\n`r.go`\n## Implementations\n`s.go`\n## Implementation\n`last.go`\n",
    "## implementation\n`lower.go`\n## IMPLEMENTATION: x\n`upper.go`\n## Implementation_x\n`no.go`\n## \u0130mplementation\n`dotted.go`\n",
    "## Implementation\n```\n`fenced/x.go`\n```\n`after/y.go`\n", "## Context\n`not/here.go`\n", "## Implementation\n`` `a/b` ``\n",
]
for t in TEXTS:
    tl = m.title_line(t)
    title_cases.append({"text": t, "out": {"line": tl, "found": tl is not None}})
    impl_cases.append({"text": t, "out": m.implementation_paths(t)})
    for name in ["ADR-0007-x.md", "adr_12.md", "7-x.md", "2026-01-02-x.md", "ADR-12345-x.md", "x.md", "\u0661\u0662-x.md", "ADR-3.md", "2026_1_x.md"]:
        a, b = m.adr_numbers(Path(name), t)
        numbers_cases.append({"name": name, "text": t, "out": {"name_n": a, "title_n": b}})

with gzip.GzipFile(HERE / "fixtures.json.gz", "wb", mtime=0) as gz:
    gz.write(json.dumps({"adr": adr_cases, "title": title_cases, "numbers": numbers_cases, "impl": impl_cases}, ensure_ascii=False).encode("utf-8"))
shutil.rmtree(TMP)
print(len(adr_cases), "adr cases", len(title_cases), "title", len(numbers_cases), "numbers", len(impl_cases), "impl")
