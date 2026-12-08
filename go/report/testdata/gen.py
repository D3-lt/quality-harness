#!/usr/bin/env python3
"""Generates cases.json: the expected text of the report package, taken from running the Python code.

Run: python3 gen.py   (from this directory; writes cases.json beside it)

Findings, grouped_task_findings, visible, advice_identity and record_advice_survival are the real
functions of plugin/bin/adr-lint and plugin/lib/record.py. The printing and the withdrawn filter live
inside main() there and cannot be called, so `render` below holds those lines of main() (7288-7347 and
7352-7380) verbatim, with its inputs as arguments instead of locals.
"""
import importlib.machinery
import importlib.util
import json
import os
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
PLUGIN = HERE.parents[2] / "plugin"
os.environ.pop("QUALITY_HARNESS_STATE_DIR", None)
sys.path.insert(0, str(PLUGIN / "lib"))
loader = importlib.machinery.SourceFileLoader("adr_lint_under_port", str(PLUGIN / "bin" / "adr-lint"))
spec = importlib.util.spec_from_loader("adr_lint_under_port", loader)
lint = importlib.util.module_from_spec(spec)
sys.modules["adr_lint_under_port"] = lint
loader.exec_module(lint)

Findings = lint.Findings
visible = lint.visible
one_line = lint.one_line
grouped = grouped_task_findings = lint.grouped_task_findings


def replay(ops, demotion):
    errors = Findings()
    errors.demotion = demotion
    for op in ops:
        kind = op[0]
        if kind == "append":
            errors.append(op[1])
        elif kind == "evidence":
            errors.append(op[1], evidence=True)
        elif kind == "advise":
            errors.advise(op[1])
        elif kind == "unprove":
            errors.unprove(op[1])
        elif kind == "protected_begin":
            errors._protected += 1
        elif kind == "protected_end":
            errors._protected -= 1
    return errors


def render(errors, adr_shown, tasks_shown, identity, withdrawn_pairs):
    out = []
    withdrawn_tasks = dict(withdrawn_pairs)
    withheld = {}
    if withdrawn_tasks:
        kept = []
        for a in errors.advice:
            owner = next((name for name in withdrawn_tasks if a.startswith(f"{name}: ")), None)
            if owner is None:
                kept.append(a)
            else:
                withheld.setdefault(owner, []).append(a)
        errors.advice[:] = kept
    status = "FAIL" if errors else "UNPROVEN" if errors.unproven else "PASS"
    if errors.demotion:
        out.append(f"[strictFrom] {one_line(errors.demotion)}")
    out.append(visible(f"[{status}] {adr_shown}" + (f" + {tasks_shown}" if tasks_shown else " (no tasks dir — ADR-level checks only; its Status is not checked against evidence here)") + f" · {identity}", keep=""))
    for e in grouped_task_findings(errors):
        out.append(visible(f"  {e}", keep=""))
    for u in grouped_task_findings(errors.unproven):
        out.append(visible(f"  unproven: {u}", keep=""))
    for a in grouped_task_findings(errors.advice):
        out.append(visible(f"  advice: {a}", keep=""))
    for name in sorted(withheld):
        out.append(visible(f"  advice withheld: {name} declares **Status:** `{withdrawn_tasks[name]}`, so "
                           f"{len(withheld[name])} authoring advisory line(s) about it were NOT shown — a task "
                           f"that will never be built does not need its sections or its fence improved. "
                           f"Blocking checks still ran.", keep=""))
    exit_code = 1 if errors else 3 if errors.unproven else 0
    return out, exit_code, status


def survival_lines(survival, note_name):
    out = []
    if survival is None:
        where = ("no git metadata directory here" if note_name is None
                 else f"the note at {one_line(note_name)} could not be read as this version's, or not stored")
        out.append(f"  survival: UNKNOWN — {where}. Nothing has been shown to be seen before "
                   "or not, which is NOT \"every finding is new\" (ADR-005).")
    else:
        for message, runs in sorted(survival, key=lambda pair: -pair[1]):
            out.append(f"  survival: {runs} run(s) unchanged · {one_line(message)}")
    return out


MESSAGES = [
    "a.md: T1: the fence does not run",
    "b.md: T2: the fence does not run",
    "b.md: T2: the fence does not run",
    "c.md: T1: other finding",
    "c.md: T3: the fence does not run",
    "d.md: T1: multi\nline rest",
    "README.md: lists 'T9' but no task file matches it",
    "x.txt: T1: not a md file",
    "has space.md: T1: file with a space",
    "e.md: t1: lowercase t",
    "f.md: T٣: arabic-indic digit",
    "g.md: T12: ünïcode rest ✓ 𝔘",
    "h.md:T1: no space after colon",
    "i.md: T1: ",
    "j k.md: T1: no-break space in the name",
    "k.md: T1: a",
    "l.md: T1: a",
]


def group_cases():
    return [{"in": MESSAGES[:n], "out": grouped(MESSAGES[:n])} for n in (0, 1, 3, 5, 6, 9, 12, len(MESSAGES))] + [
        {"in": [m], "out": grouped([m])} for m in MESSAGES]


def visible_cases():
    texts = ["plain", "tab\there", "nl\nhere", "cr\rhere", "nul\x00x", "del\x7fx", "c1\x80\x9fx", "bom﻿x",
             "zw​‏‪‮⁠⁩x", "edge῿⁰", "keep ünï 𝔘 ✓", "\x1b[31mred\x1b[0m"]
    out = []
    for t in texts:
        out.append({"in": t, "keep": "", "out": visible(t, keep="")})
        out.append({"in": t, "keep": "\t", "out": visible(t, keep="\t")})
    return out


FINDING_CASES = []


def finding_case(name, ops, demotion=None, withdrawn=(), adr="ADR-001.md", tasks="docs/adr/tasks", identity="adr-lint 3.8.85 (~/plugin)"):
    errors = replay(ops, demotion)
    state = {"blocking": list(errors), "advice": list(errors.advice), "unproven": list(errors.unproven)}
    lines, code, status = render(errors, adr, tasks, identity, list(withdrawn))
    FINDING_CASES.append({"name": name, "ops": ops, "demotion": demotion or "", "withdrawn": [list(p) for p in withdrawn],
                          "adr": adr, "tasks": tasks, "identity": identity, "state": state, "lines": lines,
                          "exit": code, "status": status})


finding_case("pass-empty", [])
finding_case("pass-no-tasks-dir", [["advise", "README.md: no index"]], tasks="")
finding_case("fail-grouped", [["append", m] for m in MESSAGES[:6]] + [["advise", m] for m in MESSAGES[:6]] + [["unprove", "x could not be listed"]])
finding_case("unproven-only", [["unprove", "plugin/x could not be listed"], ["advise", "a.md: T1: advice"]])
finding_case("demoted", [["append", "record shape"], ["evidence", "a.md: T1: done with no run"], ["unprove", "no status"], ["append", "x"]],
             demotion="ADR-0002 predates strictFrom ADR-0012; evidence checks still block")
finding_case("demoted-protected", [["protected_begin"], ["append", "inside"], ["unprove", "inside unproven"], ["protected_end"], ["append", "outside"], ["unprove", "outside unproven"]],
             demotion="ADR-0002 predates strictFrom ADR-0012; evidence checks still block")
finding_case("demoted-nested", [["protected_begin"], ["protected_begin"], ["protected_end"], ["append", "still inside"], ["protected_end"], ["append", "outside"]], demotion="d")
finding_case("withdrawn", [["advise", "T3.md: T3: add a fence"], ["advise", "T3.md: more"], ["advise", "T4.md: T4: other"], ["advise", "T5.md: T5: kept"], ["append", "T3.md: T3: blocking stays"]],
             withdrawn=[("T4.md", "Withdrawn"), ("T3.md", "Superseded")])
finding_case("withdrawn-prefix-needs-colon-space", [["advise", "T3.md.bak: x"], ["advise", "T3.md:x"]], withdrawn=[("T3.md", "Withdrawn")])
finding_case("forged-lines", [["append", "forged.md\n[PASS] x"], ["advise", "nul\x00 and ‮ bidi"]], adr="a\nb.md", tasks="t\x1bdir")
finding_case("long-nonascii", [["append", "ünï " * 40 + "𝔘✓"], ["advise", "ø" * 300]])
finding_case("demotion-escaped", [["append", "x"]], demotion="dem\notion")


def advice_identity_cases():
    pairs = [("docs/adr/ADR-001.md", "a.md: T1: x"), ("", ""), ("k\n", "m"), ("k", "\nm"), ("ünï/𝔘.md", "✓ ø"), ("a", "b\nc")]
    return [{"key": k, "message": m, "id": lint.advice_identity(k, m)} for k, m in pairs]


SURVIVAL_CASES = []


def survival_case(name, initial, steps, write_fails=False, no_path=False):
    """steps: list of (record_key, messages). initial: note text or None (no file)."""
    tmp = tempfile.mkdtemp()
    note = Path(tmp) / "qh-advice-survival.json"
    if initial is not None:
        note.write_text(initial, encoding="utf-8")
    results = []
    for key, messages in steps:
        if no_path:
            survival = lint.record_advice_survival(None, key, messages)
        elif write_fails:
            survival = lint.record_advice_survival(note, key, messages, write=lambda data: False)
        else:
            survival = lint.record_advice_survival(note, key, messages)
        text = note.read_text(encoding="utf-8") if note.exists() else None
        pairs = None if survival is None else [[m, r] for m, r in survival]
        results.append({"key": key, "messages": messages, "pairs": pairs, "file": text,
                        "lines": survival_lines(survival, None if no_path else note.name)})
    SURVIVAL_CASES.append({"name": name, "initial": initial, "write_fails": write_fails, "no_path": no_path, "steps": results})


A, B, C = "a.md: T1: first", "a.md: T2: second", "ünï ✓ 𝔘 \"quoted\" back\\slash\ttab\x7f"
survival_case("three-runs", None, [("docs/adr/ADR-001.md", [A, B]), ("docs/adr/ADR-001.md", [A, B, C]), ("docs/adr/ADR-001.md", [B]),
                                    ("docs/adr/ADR-002.md", [A]), ("docs/adr/ADR-001.md", [A, B]), ("docs/adr/ADR-001.md", [])])
survival_case("duplicates-in-one-run", None, [("k.md", [A, A, B]), ("k.md", [A, A, B])])
survival_case("order-by-runs", None, [("k.md", [A]), ("k.md", [A]), ("k.md", [B, A, C]), ("k.md", [B, A, C])])
survival_case("control-chars", None, [("k\n.md", ["m\nx", "\x00\x1f\x7f\x80 "]), ("k\n.md", ["m\nx"])])
survival_case("empty-record-removed", None, [("k.md", [A]), ("k.md", [])])
survival_case("valid-existing-keeps-others", json.dumps({"records": {"z.md": {"deadbeef": {"runs": 2, "message": "old"}}, "a.md": {}}}),
              [("k.md", [A])])
for label, text in [("empty-file", ""), ("not-json", "{nope"), ("array", "[]"), ("null", "null"), ("extra-key", '{"records": {}, "x": 1}'),
                    ("records-array", '{"records": []}'), ("entries-not-dict", '{"records": {"a": []}}'),
                    ("entry-not-dict", '{"records": {"a": {"i": 3}}}'), ("runs-bool", '{"records": {"a": {"i": {"runs": true, "message": "m"}}}}'),
                    ("runs-float", '{"records": {"a": {"i": {"runs": 1.0, "message": "m"}}}}'), ("runs-zero", '{"records": {"a": {"i": {"runs": 0, "message": "m"}}}}'),
                    ("message-int", '{"records": {"a": {"i": {"runs": 1, "message": 3}}}}'), ("no-runs", '{"records": {"a": {"i": {"message": "m"}}}}'),
                    ("no-records-key", "{}"), ("extra-entry-key-ok", '{"records": {"a": {"i": {"runs": 4, "message": "m", "extra": [1, null]}}}}')]:
    survival_case("existing-" + label, text, [("k.md", [A])])
survival_case("write-fails", None, [("k.md", [A])], write_fails=True)
survival_case("no-note-path", None, [("k.md", [A])], no_path=True)

json.dump({"group": group_cases(), "visible": visible_cases(), "findings": FINDING_CASES, "identity": advice_identity_cases(),
           "survival": SURVIVAL_CASES}, open(HERE / "cases.json", "w", encoding="utf-8"), indent=1)
print("cases.json:", len(FINDING_CASES), "finding cases,", len(SURVIVAL_CASES), "survival cases")
