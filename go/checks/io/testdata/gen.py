#!/usr/bin/env python3
"""Fixture generator for go/checks/io: runs each Python check of plugin/bin/adr-lint that needs git or files over every
ADR of docs/adr and of docs/port/golden/negative (real git, this checkout) plus hostile variants, and writes fixtures.json.
Usage: python3 -I gen.py   (run it from a clean, committed tree: HEAD and the git listing are inputs).
The test lookup (testlookup) and the record definition (record) are ports in Go: their Python answers are recorded here,
keyed by sha256 of the source read, and replayed by the test."""
import copy, gzip, hashlib, importlib.machinery, importlib.util, json, sys
from pathlib import Path

REPO = Path(__file__).resolve().parents[4]
sys.path.insert(0, str(REPO / "plugin" / "lib"))
loader = importlib.machinery.SourceFileLoader("adrlint", str(REPO / "plugin" / "bin" / "adr-lint"))
spec = importlib.util.spec_from_loader("adrlint", loader)
m = importlib.util.module_from_spec(spec)
loader.exec_module(m)
rec = sys.modules["record"]

cases = []; BLOBS = {}
LK, SNAP, LEGACY = {}, {}, {}
MODE = {"m": "exists", "raw": None}


def blob(s):
    h = hashlib.sha256(s.encode("utf-8")).hexdigest()
    BLOBS[h] = s
    return h


def sha(s):
    return hashlib.sha256(s.encode("utf-8")).hexdigest()


def lkey(kind, source, name):
    return f"{kind}|{sha(source)}|{name}"


def wrap(mod, attr, fn):
    old = getattr(mod, attr)
    setattr(mod, attr, fn(old))


def w_title(old):
    def f(source, name, suffix=""):
        r = old(source, name, suffix)
        LK[lkey("title", source, name)] = {"status": r}
        return r
    return f


def w_jsbody(old):
    def f(text, name, suffix):
        r = old(text, name, suffix)
        LK[lkey("body", text, name)] = {"status": r[0]}
        return r
    return f


def w_testbody(old):
    def f(text, name, **kw):
        r = old(text, name, **kw)
        if MODE["m"] == "exists":
            LK[lkey("body", text, name)] = {"status": "missing" if r is None else "found"}
        elif MODE["m"] == "enforce" and MODE["raw"] is not None:
            LK[lkey("enforce", MODE["raw"], name)] = {"status": "found" if r is not None else "missing"}
        return r
    return f


def w_jslookup(old):
    def f(text, name, suffix=""):
        r = old(text, name, suffix)
        if MODE["m"] == "enforce":
            LK[lkey("enforce", text, name)] = {"status": r[0]}
        return r
    return f


def w_reading(old):
    def f(text, suffix):
        r = old(text, suffix)
        LK[lkey("view", text, "")] = {"view": r[0]}
        return r
    return f


def w_readsrc(old):
    def f(p):
        r = old(p)
        MODE["raw"] = r
        return r
    return f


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


for a, fn in (("js_title_exists", w_title), ("js_test_body", w_jsbody), ("test_body", w_testbody),
              ("js_test_lookup", w_jslookup), ("js_reading", w_reading), ("read_test_source", w_readsrc)):
    wrap(m, a, fn)
wrap(rec, "snapshot_lock", w_snap)
wrap(rec, "_legacy_digest", w_legacy)


def out_of(f):
    return {"blocking": list(f), "advice": list(f.advice), "unproven": list(f.unproven)}


def rel(p):
    return str(Path(p).relative_to(REPO))


def task_json(tid, inf):
    ro = inf.get("rests_on")
    return {"id": tid, "path": rel(inf["path"]) if inf.get("path") else "", "text_ref": blob(inf.get("text") or ""),
            "vlog": inf.get("vlog") or [], "mlog": inf.get("mlog") or [], "has_mlog": bool(inf.get("has_mlog")),
            "human": bool(inf.get("human")), "acc_all": inf.get("acc_all") or "", "acc_first": inf.get("acc_first") or "",
            "tests": [{"name": n, "rel": r} for n, r in inf.get("tests", [])],
            "rests_on": ro if isinstance(ro, list) else [], "rests_on_list": isinstance(ro, list)}


def snapshot_lookups():
    d = {"lk": dict(LK), "snap": dict(SNAP), "legacy": dict(LEGACY)}
    LK.clear(); SNAP.clear(); LEGACY.clear()
    return d


def add(check, inp, f, mode="exists", **extra):
    case = {"check": check, "in": inp, "out": out_of(f)}
    case.update(extra)
    case.update(snapshot_lookups())
    cases.append(case)


tracked = m.tracked_or_unignored_paths(REPO)
GATE_DIR = str(REPO / "plugin" / "bin")
adrs = sorted(p for p in (REPO / "docs/adr").rglob("ADR-*.md")
              if len(p.relative_to(REPO / "docs/adr").parts) <= 2 and "tasks" not in p.parts)
# A negative corpus whose task directory holds a path that is not a regular file (a dangling link, a directory named
# like a task) is the lint's "could not run" case: golden/negative/run.sh owns it, these per-check replays do not.
def regular_tasks(adr):
    tdir = adr.with_suffix("") / "tasks"
    return not tdir.is_dir() or all(q.is_file() for q in tdir.glob("*.md"))


adrs += sorted(p for p in (REPO / "docs/port/golden/negative").rglob("ADR-*.md") if "tasks" not in p.parts and regular_tasks(p))

RECS = {}


def records_for(corpus_dir):
    key = rel(corpus_dir)
    if key not in RECS:
        r = m.record_files(REPO, corpus_dir, tracked)
        a = sorted(m.archived_record_numbers(REPO, corpus_dir, tracked))
        RECS[key] = {"ok": r is not None, "files": [] if r is None else [{"name": p.name, "number": n} for p, n in r],
                     "archived": a}
    return RECS[key]


def run_checks(tag, adr, readme, infos, variant=""):
    """Every infos-driven check on one record, as the caller would."""
    tj = [task_json(t, i) for t, i in infos.items()]
    base = {"tasks": tj, "readme_ref": blob(readme or ""), "record": rel(adr), "variant": variant}
    MODE["m"] = "exists"
    runs = []

    def sub(name, f):
        runs.append({"check": name, "out": out_of(f), **snapshot_lookups()})
    f = m.Findings(); m.check_receipts(infos, f); sub("receipts", f)
    f = m.Findings(); m.check_verification(infos, readme, f); sub("verification", f)
    f = m.Findings(); m.check_mutation_evidence(infos, readme, f); sub("mutation", f)
    snapshot_lookups()
    f = m.Findings(); m.check_test_lock(infos, readme, f, REPO, record=adr, tracked=tracked); sub("testlock", f)
    f = m.Findings(); m.check_tests_exist(infos, readme, f, REPO, tracked, record=adr); sub("testsexist", f)
    cases.append({"check": "scenario", "in": base, "runs": runs})


n_records = 0
for adr in adrs:
    n_records += 1
    atext = adr.read_text(encoding="utf-8", errors="replace")
    tdir = adr.with_suffix("") / "tasks"
    task_files = m.task_order(p for p in tdir.glob("*.md") if p.name.lower() != "readme.md") if tdir.is_dir() else []
    stems = [p.stem for p in task_files if m._STEM_TASK_ID.search(p.stem)]
    infos = {}
    for p in task_files:
        ttext = p.read_text(encoding="utf-8", errors="replace")
        try:
            _, info = m.check_task(p, stems, m.Findings(), REPO, tracked)
        except Exception:
            info = None
        if info is None:
            continue
        info["path"] = p
        infos[m.task_key(p, ttext)] = info
    readme_p = tdir / "README.md"
    readme = readme_p.read_text(encoding="utf-8", errors="replace") if readme_p.is_file() else None
    run_checks("record", adr, readme, infos)
    # hostile variants of the same record: each changes the evidence, never the file
    for tid, inf in (list(infos.items())[:3] if n_records <= 15 else []):
        if not inf.get("vlog"):
            continue
        v = copy.deepcopy({k: x for k, x in infos.items()})
        for k in v:
            v[k]["path"] = infos[k]["path"]
        v[tid]["vlog"] = [r.split(" · acceptance-sha256:")[0] for r in inf["vlog"]]
        run_checks("novlog-digest", adr, readme, v, "digest stripped")
        v = {k: dict(x) for k, x in infos.items()}
        v[tid] = dict(inf, vlog=list(inf["vlog"]) + ["- 2026-12-01 · abcd123 · exit 0 · `echo hi` · acceptance-sha256:" + "0" * 64 + " · ms:3"],
                      mlog=[])
        run_checks("extra-row", adr, readme, v, "forged row, no mutation log")
        v = {k: dict(x) for k, x in infos.items()}
        v[tid] = dict(inf, human=True)
        run_checks("human", adr, readme, v, "human")
        v = {k: dict(x) for k, x in infos.items()}
        v[tid] = dict(inf, text="LANE: poc\n" + (inf.get("text") or ""))
        run_checks("lane", adr, readme, v, "lane poc")
        v = {k: dict(x) for k, x in infos.items()}
        v[tid] = dict(inf, vlog=[], mlog=[], text="**Status:** done\n" + (inf.get("text") or ""))
        run_checks("done-empty", adr, readme, v, "own done, empty log")
        break
    MODE["m"] = "pointers"
    cdir = adr.parent
    rr = records_for(cdir)
    f = m.Findings(); m.check_pointers(atext, adr, f, REPO, cdir, tracked)
    add("pointers", {"name": adr.name, "text_ref": blob(atext), "corpus_dir": rel(cdir)}, f, records=rr)
    MODE["m"] = "enforce"
    f = m.Findings(); m.check_enforcement(atext, adr, f, REPO, tracked)
    add("enforcement", {"name": adr.name, "text_ref": blob(atext), "gate_dir": GATE_DIR}, f)
    MODE["m"] = "exists"

# cross-record cycles, once per corpus directory
for cdir in sorted({a.parent for a in adrs}):
    rr = records_for(cdir)
    f = m.Findings(); m.check_cross_record_cycles(REPO, cdir, tracked, f)
    add("cycles", {"corpus_dir": rel(cdir)}, f, records=rr)

# lane / needs_mutant over every task text and hostile ones
texts = []
for adr in adrs:
    tdir = adr.with_suffix("") / "tasks"
    if tdir.is_dir():
        texts += [p.read_text(encoding="utf-8", errors="replace") for p in sorted(tdir.glob("*.md"))]
AF = "# T\n\n## Affected Files\n\n| File | Change |\n|---|---|\n{rows}\n"
texts += ["LANE: poc\nx", "lane: HOTFIX  \nx", "x\nLANE: poc", " LANE:poc", "LANE: ready", "LANE: poc extra", "", "\ufeffLANE: poc",
          "LANE: poc\r\nx", "LANE:\u00a0hotfix\u3000"]
for rows in ["| `a_test.go` | add |", "| `a.go` | add |\n| `a_test.go` | edit |", "| `x/tests/a.go` | add |",
             "| `x/Tests/a.go` | add |", "| `x.test.ts` | add |", "| `x.spec.js` | add |", "| `test_x.py` | add |", "| `test-x.sh` | add |",
             "| `docs/a.md` | add |", "| none |", "", "| `a\\b\\c_test.go` | add |", "| `x/__tests__/a.js` | add |",
             "| `mytest.go` | add |", "| `a_test.go`, `b.go` | add |", "| a_test.go | add |"]:
    texts.append(AF.format(rows=rows))
for t in texts:
    cases.append({"check": "lane", "in": {"text_ref": blob(t)}, "out": {"lane": m.task_lane(t) or "", "needs": m.task_needs_mutant(t)},
                  "lookups_none": True, "lk": {}, "snap": {}, "legacy": {}})

# permanent file citations
CITES = ["README.md:1", "README.md:99999999", "README.md:0", "README.md", "README.md:01", ":3", "a:b:2", "/etc/passwd:1", "\\x:1", "C:/x:1",
         "../x.go:1", "a/../b.go:1", "a//b.go:1", "./README.md:1", "nonexistent/file.go:3", "docs/adr:1", "README.md:\u0661", "README.md:" + "9" * 1001,
         "README.md:" + "9" * 40, "docs/adr/locks/.gitattributes:1", "go/go.mod:1", "go/go.mod:2", "docs/adr/README.md:3"]
for c in CITES:
    f = m.Findings()
    m._check_permanent_file_citation(c, REPO, tracked, f, record="ADR-9-x.md", entry="permanent: fact: c; citation: file `" + c + "`")
    add("citation", {"receipt": c, "record": "ADR-9-x.md", "entry": "permanent: fact: c; citation: file `" + c + "`"}, f)

with gzip.GzipFile(Path(__file__).with_name("fixtures.json.gz"), "wb", mtime=0) as gz:
    gz.write(json.dumps({"records": n_records, "blobs": BLOBS, "cases": cases}, ensure_ascii=False, indent=0).encode("utf-8"))
print(len(cases), "cases", n_records, "records")
