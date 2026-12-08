#!/usr/bin/env python3
"""Fixture generator for go/checks: runs each Python check of plugin/bin/adr-lint over every ADR
and its tasks in docs/adr, plus hostile variants, and writes fixtures.json.
Usage: python3 -I gen.py   (from anywhere). A string value "@file:<repo path>" means: the Go test reads that file from
corpus.tar.gz, where this script froze its exact bytes (never from the live repo)."""
import gzip, importlib.machinery, importlib.util, io, json, sys, tarfile, tempfile, shutil
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO / "plugin" / "lib"))
loader = importlib.machinery.SourceFileLoader("adrlint", str(REPO / "plugin" / "bin" / "adr-lint"))
spec = importlib.util.spec_from_loader("adrlint", loader)
m = importlib.util.module_from_spec(spec)
loader.exec_module(m)

TMP = Path(tempfile.mkdtemp(prefix="checksgen-"))
cases = []


def rd(f):
    return f.blocking_out if False else None


def out_of(f):
    return {"blocking": list(f), "advice": list(f.advice)}


def add(check, inp, f, **extra):
    o = out_of(f)
    o.update(extra)
    cases.append({"check": check, "in": inp, "out": o})


def tmpfile(name, text):
    p = TMP / name
    p.write_text(text, encoding="utf-8")
    return p


def task_json(tid, inf, text=None):
    return {"id": tid, "dep": inf.get("dep", ""), "produces": inf.get("produces", ""),
            "consumes": inf.get("consumes", ""), "adds": sorted(inf.get("adds", [])),
            "text": text if text is not None else "", "has_text": text is not None}


def run_readme(text, stems, label=None):
    f = m.Findings()
    m.check_readme(tmpfile("README.md", text), stems, f)
    f2 = m.Findings()
    for x in sorted(f):  # Python iterates a set: sorted, as the port does
        f2.append(x)
    f2.advice = list(f.advice)
    add("readme", {"text": text if label is None else label, "stems": stems}, f2)


def run_vocab(readme, infos_py, tasks_json, label=None):
    f = m.Findings()
    m.check_task_status_vocabulary(infos_py, readme, f)
    add("vocab", {"readme_text": readme if label is None else label, "tasks": tasks_json}, f)


def run_dag(infos_py, tasks_json, readme, label=None):
    f = m.Findings()
    m.check_dag(infos_py, readme, f)
    add("dag", {"tasks": tasks_json, "readme_text": readme if label is None else label}, f)
    edges = [{"a": a, "b": b, "reason": r} for a, b, r in m.dag_edges(infos_py)]
    cases.append({"check": "dag_edges", "in": {"tasks": tasks_json}, "out": {"edges": edges}})
    nodes = list(infos_py.keys())
    cyc = m.find_cycle(m.dag_edges(infos_py), nodes)
    cases.append({"check": "find_cycle", "in": {"edges": edges, "nodes": nodes}, "out": {"cycle": cyc}})


def run_collisions(infos_py, tasks_json):
    f = m.Findings()
    m.check_file_collisions(infos_py, f)
    add("collisions", {"tasks": tasks_json}, f)


def run_contract(name, text, stems, label=None):
    f = m.Findings()
    m.check_contract_table(tmpfile(name, text), stems, f)
    add("contract", {"name": name, "text": text if label is None else label, "stems": stems}, f)


def run_headings(name, text, blocking, label=None):
    f = m.Findings()
    m.check_repeated_headings(Path(name), text, f, blocking)
    add("headings", {"name": name, "text": text if label is None else label, "blocking": list(blocking)}, f)


def run_fence(name, text, blocking, label=None):
    shown = text if label is None else label
    f = m.Findings()
    m.check_unterminated_fence(Path(name), text, f, blocking)
    add("fence", {"name": name, "text": shown, "blocking": blocking}, f)
    f = m.Findings()
    m.check_conflict_markers(Path(name), text, f, blocking)
    add("conflicts", {"name": name, "text": shown, "blocking": blocking}, f)


def run_lookalike(names):
    f = m.Findings()
    m.check_lookalike_names(names, f)
    add("lookalike", {"names": names}, f)


def run_dup(name, records):
    old = m.record_files
    m.record_files = lambda root, d, tracked: None if records is None else [(Path(n), num) for n, num in records]
    try:
        f = m.Findings()
        m.check_duplicate_number(Path(name), REPO, set(), f)
    finally:
        m.record_files = old
    add("dup", {"name": name, "records": [] if records is None else [{"name": n, "number": str(k)} for n, k in records],
                "listed": records is not None}, f)


def run_permanent(inner, record="ADR-9-x.md"):
    seen = []
    old = m._check_permanent_file_citation
    m._check_permanent_file_citation = lambda receipt, root, cand, errors, record=None, entry="": seen.append(
        {"receipt": receipt, "record": record, "entry": entry})
    try:
        f = m.Findings()
        m.check_permanent_disposition(inner, Path(record), f, REPO, lambda: set())
    finally:
        m._check_permanent_file_citation = old
    add("permanent", {"inner": inner, "record": record}, f, file_citations=seen)


# ---- the corpus: every ADR record of docs/adr (depth <= 2, not under tasks/) ----
tracked = m.tracked_or_unignored_paths(REPO)
adrs = sorted(p for p in (REPO / "docs/adr").rglob("ADR-*.md")
              if len(p.relative_to(REPO / "docs/adr").parts) <= 2 and "tasks" not in p.parts)
n_adr = 0
for adr in adrs:
    n_adr += 1
    rel = str(adr.relative_to(REPO))
    atext = adr.read_text(encoding="utf-8", errors="replace")
    tdir = adr.with_suffix("") / "tasks"
    task_files = m.task_order(p for p in tdir.glob("*.md") if p.name.lower() != "readme.md") if tdir.is_dir() else []
    stems = [p.stem for p in task_files if m._STEM_TASK_ID.search(p.stem)]
    run_headings(adr.name, atext, [], "@file:" + rel)
    run_fence(adr.name, atext, False, "@file:" + rel)
    run_lookalike([adr.name] + [p.name for p in task_files])
    run_contract(adr.name, atext, stems, "@file:" + rel)
    infos, tj = {}, []
    for p in task_files:
        ttext = p.read_text(encoding="utf-8", errors="replace")
        prel = str(p.relative_to(REPO))
        run_headings(p.name, ttext, ("Acceptance",), "@file:" + prel)
        run_fence(p.name, ttext, True, "@file:" + prel)
        try:
            _, info = m.check_task(p, stems, m.Findings(), REPO, tracked)
        except Exception:
            info = None
        if info is None:
            continue
        info["path"] = p
        tid = m.task_key(p, ttext)
        infos[tid] = info
        j = task_json(tid, info, ttext)
        j["text"] = "@file:" + prel
        tj.append(j)
    readme = tdir / "README.md"
    if readme.is_file():
        rrel = str(readme.relative_to(REPO))
        rtext = readme.read_text(encoding="utf-8", errors="replace")
        run_readme(rtext, stems, "@file:" + rrel)
        run_vocab(rtext, infos, tj, "@file:" + rrel)
        run_dag(infos, tj, rtext, "@file:" + rrel)
    else:
        run_dag(infos, tj, None)
    run_collisions(infos, tj)
    recs = [(a.name, int(a.name.split("-")[1])) for a in adrs]
    run_dup(adr.name, recs)
corpus_cases = len(cases)

# ---- hostile variants ----
README = "| ID | Title | Status |\n|---|---|---|\n| T1 | a | done |\n| T2 | b | pending |\n| T9 | ghost | done |\n"
run_readme(README, ["T1-a", "T2-b"])
run_readme("| Wave | Tasks |\n|---|---|\n| 1 | T1 |\n| 2 | T2, T3 |\n", ["T1-a", "T2-b", "T3-c", "T4-d", "T5-e", "T6-f"])
run_readme("| ID | S |\n|---|---|\n| T1 | x |\nT2 | y\n| T١ | arabic digit |\n", ["T1-a", "T2-b"])
run_readme("no table at all, mentions T3-c-name only\n", ["T3-c-name", "T4-d"])
run_readme("", [])
run_readme("| ID | S |\n|---|---|\n| T10 | x |\n| T1 | y |\n", ["T10-x", "T1-y", "T2-t1-made-true"])

mk = lambda **k: {"dep": "", "produces": "", "consumes": "", "adds": set(), **k}
cyc = {"T1": mk(dep="T2"), "T2": mk(dep="T1")}
run_dag(cyc, [task_json(k, v) for k, v in cyc.items()], None)
tok = {"T3": mk(consumes="`x`", produces="`y`"), "T5": mk(consumes="`y`", produces="`x`")}
run_dag(tok, [task_json(k, v) for k, v in tok.items()], "")
mixed = {"T1": mk(produces="`a`, `b`"), "T2": mk(dep="ADR-003-T4, T1", consumes="`a`"),
         "T3": mk(dep="none", consumes="none, T2"), "T4": mk(consumes="T1's output, `b`", dep='"none"'),
         "T٣": mk(dep="t1")}
WAVE = "| Wave | Task |\n|---|---|\n| 1 | T1 |\n| 1 | T2 |\n| 2 | T3 |\n| 2 | T4 |\n"
run_dag(mixed, [task_json(k, v) for k, v in mixed.items()], WAVE)
ORDER = "| Order | Task |\n|---|---|\n| ١ | T1 |\n| 2 | T2 |\n| 3 | T3, T4 |\n\n| Wave | x |\n|--|--|\n| 1 | T2 |\n"
run_dag(mixed, [task_json(k, v) for k, v in mixed.items()], ORDER)
tri = {"T1": mk(dep="T3"), "T2": mk(dep="T1"), "T3": mk(dep="T2"), "T4": mk()}
run_dag(tri, [task_json(k, v) for k, v in tri.items()], None)

col = {"T1": mk(adds={"a.go", "b.go"}), "T2": mk(adds={"a.go"}), "T3": mk(adds={"a.go", "b.go"})}
run_collisions(col, [task_json(k, v) for k, v in col.items()])

CT = """# ADR

## Inter-task Contracts

| Contract | Producer | Consumer |
|---|---|---|
| Alpha | T1 | T2 |
| Beta | none here | T2 |
| Gamma | T7 | T1 |
| <placeholder> | T9 | T9 |
| none | x | y |
| `a very long contract name that goes past forty characters for sure` | | T8 |
Delta | T1 | t2, T5
| short |
"""
run_contract("ADR-1-x.md", CT, ["T1-a", "T2-b"])
run_contract("ADR-2-x.md", "# ADR\n\n## Other\n\ntext\n", ["T1-a"])
run_contract("ADR-3-x.md", "# ADR\n\n## Inter-task Contracts\n\nNo table, just prose T1.\n", ["T1-a"])

ST = "| ID | Title | Status | Owner |\n|---|---|---|---|\n"
rows = ["| T1 | a | **partial** (2026-01-01) | m |", "| T2 | b | running | m |", "| T3 | c | withdrawn | m |",
        "| T4 | d | superseded | m |", "| T5 | e | Superseded by T9 | m |", "| T6 | f | — | m |",
        "| T7 | g | done | m |", "| T8 | h | `Cancelled` | m |", "| T9 | i | 90% | m |", "| T10 | j | | m |",
        "| [T11](x.md) | k | wip | m |", "T12 | l | blocked-ish | m", "| T13 | n | deferred |"]
README2 = ST + "\n".join(rows) + "\n\n| Wave | Task | Depends-on |\n|---|---|---|\n| 1 | T1 | T3, T5, T6 |\n"
texts = {"T3": "# T3\n\n**Status:** withdrawn\n", "T4": "# T4\n**Status:** abandoned\n", "T5": "# T5\nStatus: superseded by T9\n",
         "T8": "# T8\n\n**Status:** canceled\n"}
infos2, tj2 = {}, []
for i in range(1, 14):
    tid = f"T{i}"
    path = tmpfile(f"{tid}.md", texts[tid]) if tid in texts else None
    infos2[tid] = {"dep": "", "produces": "", "consumes": "", "adds": set(), **({"path": path} if path is not None else {})}
    tj2.append(task_json(tid, {}, texts.get(tid)))
run_vocab(README2, infos2, tj2)
run_vocab("", infos2, tj2)
run_vocab("no table\n", infos2, tj2)

run_lookalike(["ADR-001-x.md", "ＡＤＲ-００１-x.md", "\u0422\u0031-x.md", "\u03a4\u0032-foo.md", "Ｔ３-x.md",
               "\u0410DR-007-x.md", "T1-x.md", "notes.md", "\u0430dr-5-x.md", "١٢-x.md", "adr_12.md", "ＡＤＲ-００１"])
run_dup("ADR-1-a.md", [("ADR-1-a.md", 1), ("ADR-1-b.md", 1), ("ADR-1-c.md", 1), ("ADR-2-a.md", 2)])
run_dup("ADR-2-a.md", [("ADR-1-a.md", 1), ("ADR-2-a.md", 2)])
run_dup("ADR-9-z.md", [("ADR-1-a.md", 1)])
run_dup("ADR-1-a.md", None)

PERM = [
    "permanent: boundary: this is the choice", "permanent: boundary:", "permanent: boundary:   ",
    "permanent: boundary: x; citation: file `a.go:1`", "permanent: boundary: x ;  Citation : y",
    "permanent: boundary: x; c\u0131tation: y", "permanent: boundary: x; c\u0130tation: y",
    "permanent: fact: claim; citation: file `go/a.go:12`", "permanent: fact: claim; citation: version `lib@1.2`",
    "permanent: fact: claim; citation: version `lib@`", "permanent: fact: claim; citation: version `@1`",
    "permanent: fact: claim; citation: version `lib`", "permanent: fact: claim; citation: url https://example.com/a",
    "permanent: fact: claim", "permanent: fact: a; citation: x; citation: y", "permanent: fact: ; citation: url https://a.b",
    "permanent: fact: c; citation:  url https://a.b", "permanent: fact: c; citation:url https://a.b",
    "permanent: fact: c; citation: nonsense", "permanent: fact: c; citation: file `a\nb`",
    "permanent", "permanent: because I said so", "Permanent: Boundary: x", "permanent : fact : x", "permanent:boundary:x",
    "permanent: boundary: " + "long " * 30, "permanent: fact: c; citation: url http://a.b", "perm",
]
URLS = ["https://example.com", "https://example.com/a/b", "https://Example.COM/x", "https://a.b:443/x", "https://a.b:99999/x",
        "https://a.b:abc/x", "https://a.b:/x", "https://user@a.b/x", "https://a.b/x?q=1", "https://a.b/x#f", "https://",
        "https:///path", "https://a b.c/x", "https://a.b/x y", "https://a.b\\x", "https://[::1]/x", "https://[::1]:8080/x",
        "https://[1.2.3.4]/x", "https://[zz]/x", "https://[::1/x", "https://::1]/x", "https://[v1.x]/x", "https://-a.b/",
        "https://a-.b/", "https://a..b/", "https://a.b./x", "https://" + "a" * 64 + ".com", "https://" + "a" * 63 + ".com",
        "https://\u00e9x.com", "https://\uff41.com/x", "https://a.b/\u00e9", "https://a.b:65535", "https://a.b:65536",
        "https://a_b.c", "https://[fe80::1%25eth0]/x", "https://K.com", "HTTPS://a.b", "https://a.b/\tx", "https://a.b/x\x01",
        "https://exa\uff0fmple.com", "https://a.b:\u0663/x", "https://1.2.3.4/x", "https://localhost"]
for u in URLS:
    PERM.append("permanent: fact: c; citation: url " + u)
for p in PERM:
    run_permanent(p)
run_permanent("permanent: boundary: x", "")

FENCE_CASES = {
    "open": "# T\n\n## Acceptance\n\n```bash\necho hi\n\n## Verification Log\n",
    "closed": "# T\n\n## Acceptance\n\n```bash\necho hi\n```\n\n## Verification Log\n",
    "tilde": "# T\n~~~\nx\n```\ny\n",
    "four": "# T\n````md\n```bash\nx\n```\n## S\n",
    "backtickinfo": "# T\n```a`b\n## S\n",
    "frontmatter": "---\nfence: ```\n---\n## A\n```\nx\n",
    "crlf": "# T\r\n## A\r\n```\r\nx\r\n",
    "indent": "# T\n  ```\n  x\n",
    "closeinfo": "# T\n```\nx\n``` bad\n## S\n",
    "bom": "\ufeff---\nk: v\n---\n## A\n",
}
for k, t in FENCE_CASES.items():
    run_fence(f"{k}.md", t, True)
    run_fence(f"{k}.md", t, False)
CONF = {
    "hunk": "a\n<<<<<<< HEAD\nx\n=======\ny\n>>>>>>> branch\nb\n",
    "lone_eq": "Title\n=======\nbody\n",
    "lone_gt": "a\n>>>>>>> x\n",
    "fenced_both": "```\n<<<<<<< HEAD\nx\n=======\n>>>>>>> b\n```\n",
    "fence_inside": "<<<<<<< a\n```\nx\n=======\n>>>>>>> b\n```\n",
    "open_fenced_close_not": "```\n<<<<<<< a\n```\nx\n>>>>>>> b\n",
    "diff3": "<<<<<<< a\nx\n||||||| base\ny\n=======\nz\n>>>>>>> b\n",
    "eight": "<<<<<<<< a\n>>>>>>>>\n",
    "tab": "<<<<<<<\tx\n>>>>>>>\n",
    "two": "<<<<<<< a\n>>>>>>> b\n<<<<<<< c\n>>>>>>> d\n",
}
for k, t in CONF.items():
    run_fence(f"c-{k}.md", t, True)
    run_fence(f"c-{k}.md", t, False)
HEAD = {
    "acc2": "# T\n\n## Acceptance\n\na\n\n## Acceptance\n\nb\n",
    "other2": "# T\n## Notes\nx\n## Notes\ny\n## Notes\nz\n## Tests\n## Tests\n",
    "none": "# T\n## A\n## B\n",
    "spaces": "# T\n##  \n## \n## X  \n## X\n",
    "fenced": "# T\n```\n## A\n```\n## A\n",
    "unicode": "## \u00e9\n## \u00e9\n## \u2003x\u2003\n## \u2003x\u2003\n",
}
for k, t in HEAD.items():
    run_headings(f"{k}.md", t, ())
    run_headings(f"{k}.md", t, ("Acceptance", "Notes"))

labels = set()


def collect(v):
    if isinstance(v, str):
        if v.startswith("@file:"):
            labels.add(v[len("@file:"):])
    elif isinstance(v, list):
        for x in v:
            collect(x)
    elif isinstance(v, dict):
        for x in v.values():
            collect(x)


collect(cases)
with gzip.GzipFile(Path(__file__).with_name("corpus.tar.gz"), "wb", mtime=0) as gz:
    with tarfile.open(fileobj=gz, mode="w", format=tarfile.PAX_FORMAT) as tf:
        for rel in sorted(labels):
            raw = (REPO / rel).read_bytes()
            ti = tarfile.TarInfo(rel)
            ti.size, ti.mtime, ti.mode = len(raw), 0, 0o644
            tf.addfile(ti, io.BytesIO(raw))
json.dump({"repo_cases": corpus_cases, "adrs": n_adr, "cases": cases}, open(Path(__file__).with_name("fixtures.json"), "w"),
          ensure_ascii=False, indent=0)
shutil.rmtree(TMP)
print(len(cases), "cases", n_adr, "adrs", corpus_cases, "from the corpus")
