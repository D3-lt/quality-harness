#!/usr/bin/env python3
"""Fixture generator for TestsTableRows and LockBlocksDone (go/checks/io/testsrows.go): runs record.py's
tests_table_rows and lock_blocks_done over every tracked task file of this repository plus hostile texts, and writes
cases.json.gz beside this file. Usage: python3 -I go/checks/io/testdata/rows/gen.py, from a clean committed tree
(HEAD, the git listing and the lock files are inputs), then record the world the lock cases read:
ADRLINT_FREEZE_ROWS=testdata/rows/world.json.gz go test ./checks/io -run TestFreezeRowsWorld   (in go/)
snapshot_lock and _legacy_digest are the TestLookup port in Go: their Python answers are recorded per case."""
import gzip, hashlib, json, subprocess, sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[4]
sys.path.insert(0, str(REPO / "plugin" / "lib"))
import record as rec  # noqa: E402

BLOBS = {}
SNAP, LEGACY = {}, {}


def blob(s):
    h = hashlib.sha256(s.encode("utf-8")).hexdigest()
    BLOBS[h] = s
    return h


def w_snap(old):
    def f(root, tests_rows, hasher=None):
        r = old(root, tests_rows, hasher)
        SNAP["\x1e".join(f"{n}\x1f{rl}" for n, rl in tests_rows) + "|" + str(hasher)] = {
            "has_check": r["check"] is not None, "check": r["check"] or "", "hasher": r["hasher"],
            "bodies": [[a, b, d] for (a, b), d in r["bodies"].items()],
            "unproven": [[a, b] for a, b in sorted(r["unproven"])], "unreadable": sorted(r["unreadable"])}
        return r
    return f


def w_legacy(old):
    def f(root, rel, name, **legacy):
        r = old(root, rel, name, **legacy)
        LEGACY[f"{rel}|{name}|{next(iter(legacy))}"] = {"ok": r is not None, "digest": r or ""}
        return r
    return f


rec.snapshot_lock = w_snap(rec.snapshot_lock)
rec._legacy_digest = w_legacy(rec._legacy_digest)

listed = subprocess.run(["git", "-C", str(REPO), "ls-files", "-z"], capture_output=True, check=True, timeout=60).stdout
paths = sorted(p for p in listed.decode("utf-8").split("\x00")
               if p.endswith(".md") and "/tasks/" in p and (REPO / p).is_file())  # a dangling link is not a task file
repo_texts = [(p, (REPO / p).read_bytes().decode("utf-8", "replace")) for p in paths]

T = "# T\n\n**Status:** todo\n\n## Tests\n\n{body}\n\n## Verification Log\n\n"
HDR = "| Test name | File |\n|---|---|\n"
BODIES = [
    "", HDR.rstrip("\n"), HDR + "| `TestA` | `a_test.go` |", HDR + "| `Test\\|A` | `a\\|b_test.go` |",
    HDR + "| Test\\|A | a_test.go |", HDR + "| a \\| b | c |", "| Test name |\n|---|\n| `TestA` |", "| `TestA` |",
    "Test name | File\n---|---\nTestA | a_test.go", "a | b is a sentence, not a row", "| a | b is a row outside a table",
    HDR + "| — | `a.go` |\n| - | a.go |\n| `-` | a.go |\n| `—` | a.go |", HDR + "| TestA | `a\\b\\c_test.go` |",
    HDR + "|  | a.go |\n| TestA |  |\n| `` | a.go |\n| ` ` | a.go |", HDR + "| :--: | a.go |\n| - : | b.go |\n| -x | c.go |",
    "| TEST NAME | FILE |\n|---|---|\n| Test names | n.go |\n| `test name` | t.go |\n|  Test Name here | h.go |",
    HDR + "| `A` or `B` | `x.go` `y.go` |", HDR + "|  `A`　 | x.go  |\n|  A　 |  x.go |",
    HDR + "| `A | x.go |\n| A` | x.go` |", HDR + "| A | a.go | extra |\n| B | b.go | | |",
    "| Name | Path |\n|---|---|\n| A | a.go |", HDR + "| A | a.go |\n- a list item ends the table\n| B | b.go |\nC | c.go",
    HDR + "| A | a.go |\n\nD | d.go\n| E | e.go |", "```\n| A | a.go |\n```\n" + HDR + "| B | b.go |",
    HDR + "| `A`\t| `a.go`\t|", HDR + "|A|a.go|\n|B|b.go", HDR + "| A | a.go \\|", "|---|---|\n| A | a.go |",
]
hostile = [T.format(body=b) for b in BODIES]
hostile += [t.replace("\n", "\r\n") for t in hostile[:8]]
hostile += ["", "## Tests\n| A | a.go |", "## Tests\n| A | a.go |\n## Tests\n| B | b.go |", "## tests\n| A | a.go |",
            "## Tests  \n| A | a.go |", "```\n## Tests\n| A | a.go |\n```\n", "## Tests\r\n| A | a.go |\r\n",
            "## Tests\r| A | a.go |\r| B | b.go |", "﻿## Tests\n| A | a.go |", "## Tests\n| A | a.go | | B | b.go |"]

cases = []
for p, t in repo_texts:
    cases.append({"kind": "rows", "src": p, "text_ref": blob(t), "rows": rec.tests_table_rows(t)})
for i, t in enumerate(t.replace("\n", "\r\n") for _p, t in repo_texts[:40]):
    cases.append({"kind": "rows", "src": f"crlf {paths[i]}", "text_ref": blob(t), "rows": rec.tests_table_rows(t)})
for i, t in enumerate(hostile):
    cases.append({"kind": "rows", "src": f"hostile {i}", "text_ref": blob(t), "rows": rec.tests_table_rows(t)})

# lock: every task file, then hostile variants of the first few that carry a lock
LOCK_RED = "- 2026-12-01 · abcd123 · exit 1 · `x` · test-lock-sha256:" + "1" * 64 + " · test-lock-b64:e30"
excluded = []


def lock_case(src, text):
    SNAP.clear(); LEGACY.clear()
    try:
        blocks = rec.lock_blocks_done(text, REPO)
    except Exception as e:  # a Python crash has no Go answer to compare; counted and named in the report
        excluded.append(f"{src}: {type(e).__name__}: {e}")
        return
    cases.append({"kind": "lock", "src": src, "text_ref": blob(text), "blocks": bool(blocks),
                  "lk": {}, "snap": dict(SNAP), "legacy": dict(LEGACY)})


def vlog_variants(t):
    import re
    yield "no lock", re.sub(r" · test-lock-[^\n]*", "", t)
    yield "zeroed digest", re.sub(r"test-lock-sha256:[0-9a-f]{64}", "test-lock-sha256:" + "0" * 64, t, count=1)
    yield "lock file gone", re.sub(r"test-lock-file:[^ \n·]+", "test-lock-file:docs/adr/locks/absent.lock", t)
    yield "later red, other lock", t.rstrip("\n") + "\n" + LOCK_RED + "\n"
    rows = rec.tests_table_rows(t)
    if rows and "## Tests\n" in t:
        head, tail = t.split("## Tests\n", 1)
        yield "tests renamed", head + "## Tests\n" + tail.replace(rows[0][0], rows[0][0] + "Renamed", 1)
    yield "tests emptied", re.sub(r"## Tests\n(?:(?!## )[^\n]*\n)*", "## Tests\n\n", t, count=1)


for p, t in repo_texts:
    lock_case(p, t)
n_var = 0
for p, t in repo_texts:
    if n_var >= 8 or "test-lock-sha256:" not in t:
        continue
    n_var += 1
    for name, v in vlog_variants(t):
        lock_case(f"{name} {p}", v)
for i, body in enumerate(["- 2026-12-01 · abcd123 · exit 0 · `x`", "- 2026-01-01 · abcd123 · exit 0 · `x`",
                          "- 2026-12-01 · abcd123 · exit 1 · `x`", "", LOCK_RED,
                          "- 2026-12-01 · abcd123 · exit 1 · `x` · test-lock-sha256:" + "2" * 64 + " · test-lock-b64:!!"]):
    lock_case(f"hostile log {i}", T.format(body=HDR + "| `TestA` | `a_test.go` |") + body + "\n")

with gzip.GzipFile(HERE / "cases.json.gz", "wb", mtime=0) as gz:
    gz.write(json.dumps({"blobs": BLOBS, "cases": cases, "excluded": excluded}, ensure_ascii=False,
                        indent=0).encode("utf-8"))
print(len(cases), "cases", sum(c["kind"] == "rows" for c in cases), "rows",
      sum(c["kind"] == "lock" for c in cases), "lock", len(excluded), "excluded")
