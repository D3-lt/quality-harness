#!/usr/bin/env python3
"""Fixture generator for go/checks/task: runs check_task of plugin/bin/adr-lint over every task file of the frozen
corpus bundle (go/checks/testdata/corpus.tar.gz, extracted outside any repository, so root and tracked are None) plus
hostile variants of the first files, and writes fixtures.json.gz. Python's `bash -n` answers are recorded by the
sha256 of the fence and replayed by the test. Usage: python3 -I gen.py  (from anywhere)."""
import gzip, hashlib, importlib.machinery, importlib.util, json, re, sys, tarfile, tempfile
from pathlib import Path

REPO = Path(__file__).resolve().parents[4]
sys.path.insert(0, str(REPO / "plugin" / "lib"))
loader = importlib.machinery.SourceFileLoader("adrlint", str(REPO / "plugin" / "bin" / "adr-lint"))
spec = importlib.util.spec_from_loader("adrlint", loader)
m = importlib.util.module_from_spec(spec)
loader.exec_module(m)

TMP = Path(tempfile.mkdtemp(prefix="taskgen-"))
with tarfile.open(REPO / "go" / "checks" / "testdata" / "corpus.tar.gz") as tf:
    tf.extractall(TMP)

SHELL = {}
_old = m.fence_parses


def fence_parses(fence, bash=None):
    r = _old(fence, bash)
    SHELL[hashlib.sha256(fence.encode("utf-8")).hexdigest()] = [r[0], r[1]]
    return r


m.fence_parses = fence_parses
cases = []


def run(label, path, stems, text=None, ref=None):
    errors = m.Findings()
    covers, info = m.check_task(path, stems, errors, None, None)
    ro = None
    if info is not None:
        ro = info["rests_on"]
        ro = "unreadable" if ro is m.RESTS_ON_UNREADABLE else ro
    cases.append({
        "label": label, "name": path.name, "stems": stems,
        "ref": ref, "text": text,
        "blocking": list(errors), "advice": list(errors.advice), "unproven": list(errors.unproven),
        "covers": sorted(covers), "info": None if info is None else {
            "dep": info["dep"], "produces": info["produces"], "consumes": info["consumes"], "vlog": info["vlog"],
            "mlog": info["mlog"], "has_mlog": info["has_mlog"], "human": info["human"], "acc_all": info["acc_all"],
            "acc_first": info["acc_first"], "tests": [list(t) for t in info["tests"]], "adds": sorted(info["adds"]),
            "rests_on": ro},
    })


VARIANTS = [
    ("nul", lambda t: t + "\x00"),
    ("proofmap-v1", lambda t: t.replace("\n## ", "\n**Proof map:** v1\n\n## ", 1)),
    ("proofmap-twice", lambda t: t.replace("\n## ", "\n**Proof map:** v1\n**Proof map:** v2\n\n## ", 1)),
    ("rests-dup", lambda t: t.replace("\n## ", "\n**Rests-on:** `a`, `b`, `a`\n\n## ", 1)),
    ("rests-unreadable", lambda t: t.replace("\n## ", "\n**Rests-on:** `a\n\n## ", 1)),
    ("rests-none", lambda t: t.replace("\n## ", "\n**Rests-on:** none - one thing\n\n## ", 1)),
    ("blocked-mood", lambda t: t.replace("\n## ", "\n**Blocked-on:** when the weather clears\n\n## ", 1)),
    ("blocked-sibling", lambda t: t.replace("\n## ", "\n**Blocked-on:** T1 lands\n\n## ", 1)),
    ("awaiting-vague", lambda t: t.replace("\n## ", "\n**Awaiting-decision:** a decision\n\n## ", 1)),
    ("depends-self-unknown", lambda t: t.replace("\n## ", "\n**Depends-on:** T99, ADR-777-T1\n\n## ", 1)),
    ("step1-docs", lambda t: re.sub(r"(?m)^1\..*$", "1. update the docs", t, count=1)),
    ("no-acceptance-fence", lambda t: t.replace("```bash", "```python")),
    ("inert-guard", lambda t: t.replace("```bash\n", "```bash\nset -e\n! grep -q FAIL out\ntrue\n", 1)),
    ("bg-wait", lambda t: t.replace("```bash\n", "```bash\nsleep 1 &\nwait\n", 1)),
    ("bad-parse", lambda t: t.replace("```bash\n", "```bash\nif then fi (\n", 1)),
    ("vlog-bad-row", lambda t: t + "\n- 2026-01-01 · abc1234 · exit 0 · nothing\n"),
    ("vlog-future", lambda t: t + "\n- 2999-01-01 · abc1234 · exit 0 · `x` · acceptance-sha256:" + "0" * 64 + "\n"),
    ("mlog-bad-row", lambda t: t.replace("## Mutation Log", "## Mutation Log\n- not a row", 1)),
    ("reachability", lambda t: t + "\n## Reachability\n"),
]

n = 0
for tdir in sorted(TMP.glob("docs/adr/*/tasks")):
    files = m.task_order(p for p in tdir.glob("*.md") if p.name.lower() != "readme.md")
    stems = [p.stem if m._STEM_TASK_ID.search(p.stem) else (m.task_key(p, p.read_text(errors="replace", encoding="utf-8")) or p.stem) for p in files]
    for p in files:
        rel = str(p.relative_to(TMP))
        run("file", p, stems, ref=rel)
        n += 1
        if n <= len(VARIANTS) * 4:
            text = p.read_text(errors="replace", encoding="utf-8")
            for vname, fn in VARIANTS[(n - 1) % len(VARIANTS):][:2]:
                vdir = TMP / "variants" / f"{n}-{vname}"
                vdir.mkdir(parents=True, exist_ok=True)
                vp = vdir / p.name
                vt = fn(text)
                vp.write_text(vt, encoding="utf-8")
                run(vname, vp, stems, text=vt)

out = Path(__file__).resolve().parent / "fixtures.json.gz"
with open(out, "wb") as raw, gzip.GzipFile(fileobj=raw, mode="wb", compresslevel=9, mtime=0) as f:
    f.write(json.dumps({"cases": cases, "shell": SHELL}, ensure_ascii=False, sort_keys=True).encode("utf-8"))
print(len(cases), "cases,", len(SHELL), "fences ->", out)
