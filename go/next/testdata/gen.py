#!/usr/bin/env python3
"""Generates cases.json: what plugin/bin/adr-next's sign-off regexes answer, taken from running them.

Run: python3 gen.py   (from this directory; writes cases.json.gz beside it, byte-stable: mtime 0)

The patterns are adr-next's own compiled objects (the script is loaded as a module); the two inline
patterns of closes_with_approval are read out of its source. Each runs over boundary strings built
below and over every sign-off note found in this repository's task files and tests. Per pattern and
string it records, sparsely (an absent entry is no match): every finditer span, match at 0 (at every
position for NEGATION_LABEL, which the reader calls with a pos), fullmatch, search with pos/endpos, and
sub with the repl the reader uses.
Spans are code points.
"""
import gzip
import importlib.machinery
import importlib.util
import inspect
import json
import os
import re
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[2]
PLUGIN = REPO / "plugin"
os.environ.pop("QUALITY_HARNESS_STATE_DIR", None)
sys.path.insert(0, str(PLUGIN / "lib"))
loader = importlib.machinery.SourceFileLoader("adr_next_under_port", str(PLUGIN / "bin" / "adr-next"))
spec = importlib.util.spec_from_loader("adr_next_under_port", loader)
nxt = importlib.util.module_from_spec(spec)
sys.modules["adr_next_under_port"] = nxt
loader.exec_module(nxt)

src = inspect.getsource(nxt.closes_with_approval)
trail = re.search(r're\.sub\(r"([^"]+)", "", text\)', src)
label = re.search(r're\.fullmatch\(r"([^"]+)", before, re\.I\)', src)
assert trail and label, "closes_with_approval no longer holds its two inline patterns"

# Go name -> (pattern, sub repl or None). The repl is the one the reader passes.
PATTERNS = {
    "Affirmative": (nxt.AFFIRMATIVE, None),
    "Negative": (nxt.NEGATIVE, None),
    "NegatedAffirmative": (nxt.NEGATED_AFFIRMATIVE, None),
    "NegationLabel": (nxt.NEGATION_LABEL, None),
    "QuestionedVerdict": (nxt.QUESTIONED_VERDICT, None),
    "TakenBack": (nxt.TAKEN_BACK, None),
    "Neutralised": (nxt.NEUTRALISED, " "),
    "HookNamed": (nxt.HOOK_NAMED, " "),
    "StopCondition": (nxt.STOP_CONDITION, " "),
    "StopConditionMeasure": (nxt.STOP_CONDITION_MEASURE, None),
    "StopConditionVerdict": (nxt.STOP_CONDITION_VERDICT, None),
    "StopConditionDenied": (nxt.STOP_CONDITION_DENIED, None),
    "StopConditionNegated": (nxt.STOP_CONDITION_NEGATED, None),
    "StopConditionUnmet": (nxt.STOP_CONDITION_UNMET, None),
    "RedRun": (nxt.RED_RUN, None),
    "GreenRun": (nxt.GREEN_RUN, None),
    "ClauseBreak": (nxt.CLAUSE_BREAK, None),
    "AbsentFailure": (nxt.ABSENT_FAILURE, r"\1 "),
    "FailWord": (nxt.FAIL_WORD, " "),
    "Quoted": (nxt.QUOTED, None),
    "ProgramMarker": (nxt.PROGRAM_MARKER, None),
    "ClosingBreak": (nxt.CLOSING_BREAK, None),
    "ClosingApproval": (nxt.CLOSING_APPROVAL, None),
    "ClosingTrail": (re.compile(trail.group(1)), ""),
    "VerdictLabel": (re.compile(label.group(1), re.I), None),
    "VlogHuman": (nxt.VLOG_HUMAN_RE, None),
    "HumanMutantNote": (nxt.HUMAN_MUTANT_NOTE, None),
}

# --- boundary strings -------------------------------------------------------------------------
PHRASES = """pass passed passes passe passing confirm confirmed confirms observed verified signed off signed-off signedoff
approved ship shipped done ok OK Ok okay block blocked blocks blocking stop stopped stops stopping fail failed fails failing
failure failures refuse refused refuses refusing refus withdraw withdrawn withdraws withdrawing reject rejected rejects
rejecting cannot abort aborted aborts aborting
not approved|never shipped|didn't pass|didn’t pass|isn't done|not yet signed off|has not yet been approved|never ever approved
no longer verified|not been being ok|NOT done: no real rollback|not approved: waiting on QA|aren't confirmed|n't pass
done? no|passed? not really|ok ? not|done?no|approved?nothing
approved, then revoked|passed; later reverted|verified. rolled back|ok — now revoked|approved – but rolled  back
approval was revoked|sign-off has been reverted|signoff now rolled back|sign off is was revoked|verdict revoked|verdict was has been revoked
the expired token was revoked|verified: rolled back to the previous release
not blocked|never failed|didn't fail|no visible blocking|no blocking issues|no progress and stopped|No we must stop
no change yet blocking|no, it failed|no tests failed|no failed tests|no failures|no failure|no checks failed
fail-to-pass|FAIL_TO_PASS|fail_to-pass|fail to pass|x-fail-to-pass|refused-unverifiable 0|blocked-total: 3|failed-on-ios18
a-b=12|a-b 7|a-b:9|a-b 9x|no canary-failed code|no, canary-failed code|a canary-failed code|no x-y-blocked tests
stop word|stop-words|stopwords|the stop word check failed|drops the word 'failed'|without the word «blocked»|removed words "refused"
omit the word `stop`|stripping word ‘aborted’|without the words “cannot”|drop the word 'failed's
SessionStart and Stop|SessionStart, Stop|Stop/PreToolUse|PostToolUse or UserPromptSubmit|Stop hook|Stop hooks|Stop event|Stop events
Stop the release|Stop failed|SubagentStart , and Stop|Stop-hook|xStop hook
Stop Condition|stop condition's|Stop Conditions’s|stop  conditions|stop conditional|under the Stop Condition|within the task's|within the task’s
per the|see the|beneath|met|reached|hit|triggered|applies|applied|holds|satisfied|exceeded|violated|unmet|unreached|unhit
not met|was not being met|wasn't reached|no longer met|not no longer met|never not reached|not unmet|met per the Stop Condition
red run|green run|red  run 111: TestAlpha failed; green run 222: ok|but|then|however|butter|thence
no tests failed but x|the claim that no tests failed is false|(no failures)|; no jobs failed.|— no failed cases —
-> 'refusing'|→ "fails"|exit 1 'refusing an empty tag'|exited code 2 `rejected`|exit status -3 "x"|printed 'failed'|prints: "blocked"
outputs `cannot`|stdout 'stop'|stderr: "abort"|echoed 'failed'|echoes "x"|echo `x`|reprinted 'failed'|print 'x'
QA said 'fails on Safari'|confirmed 'rejected'|didn't 'quote'|'a'b'|"unterminated|`code`
approved|verdict approved|and then approved|so verified by M|confirmed by the owner on 2026-10-21|approved 21 October 2026
approved 21.10.2026|observed on 3rd Mar 2025|signed-off by a.b@c 1/2/26|approved 2FA rollout|passed 0 tests|verified by o'neil
21.10.2026|1,000|a. b|a, b|x - y|x-y|a;b|a:b|a—b|a–b|.5|5.|٣.٤
- 2026-10-21 · human-observed · approved|- 2026-10-21 · human-observed · |- 2026-10-21 · human-observed ·  x
mutant killed · test exit 1 · rest|mutant x_y · test exit 12 · |mutant · test exit 1 · |mutant k test exit 1""".replace("\n", "|").split("|")
PHRASES = [p for chunk in PHRASES for p in ([chunk] if " " in chunk.strip() or chunk in ("",) else chunk.split(" ")) if p != ""]
CONTEXT = ["", "x", "X", "_", "-", "'", "’", "1", "٣", "é", "ſ", "K", "İ", "ı", " ", "\n", ".", ",", ";", ":", "—", "–",
           "?", '"', "`", "(", ")", " ", "\v", "\x1c", " ", "❌", "a ", " a", "no ", "not "]
SPECIAL = ["", " ", "\n", "\n\n", "x\n", ".\n", ";, \n", " :", ":", "'", "''", "' '", "’", "paſſed", "PAſS", "oK", "İ", "ı",
           "approvedİ", "Kok", "fİnished", "ok\n", "ok\nx", "not\nok", "no\n\nfailures", "\nno failures\n", "a\nno tests failed\nb",
           "stop condition ", "under ", "not ", "never \n", "x not", "1,000.5", "end.", "end. ", "end.\n"]

strings = []
seen = set()


def add(s):
    if s not in seen:
        seen.add(s)
        strings.append(s)


for s in SPECIAL:
    add(s)
for p in PHRASES:
    for v in {p, p.upper(), p.title()}:
        add(v)
        for c in CONTEXT if v == p else ("x", " ", "ı", "K", "\n"):
            add(c + v)
            add(v + c)
    for a, b in (("x", "x"), (" ", " "), ("'", "'"), ("-", "-"), ("1", "1"), ("İ", "ı"), ("\n", "\n"), ("(", ")")):
        add(a + p + b)
# Sign-off notes as written: every human-observed line of a tracked markdown file, and every one a test spells.
tracked = subprocess.run(["git", "-C", str(REPO), "ls-files", "-z", "--", "*.md", "tests/*.mjs", "tests/*.py"],
                         capture_output=True, check=True, timeout=60).stdout.decode().split("\0")
for name in sorted(t for t in tracked if t and (REPO / t).is_file()):
    text = (REPO / name).read_text(encoding="utf-8", errors="replace")
    if name.endswith(".md"):
        for line in text.split("\n"):
            if "human-observed · " in line:
                add(line.strip())
                add(line.split("human-observed · ", 1)[1].strip())
    else:
        for m in re.finditer(r"human-observed · ([^`'\"\n]+)", text):
            add(m.group(1))

# --- expectations -----------------------------------------------------------------------------
out = {}
for name, (rx, repl) in PATTERNS.items():
    find, match, full, sub, pos = {}, {}, [], {}, {}
    # A pattern that matches the empty string (only the "verdict" label) matches at every position: its finditer and
    # search answers are kept for short strings only, where they still cover the empty-match rule.
    empty_ok = rx.fullmatch("") is not None
    for i, s in enumerate(strings):
        if empty_ok and len(s) > 12:
            if rx.fullmatch(s):
                full.append(i)
            if (m := rx.match(s)):
                match[i] = [[0, m.end()]]
            continue
        spans = [[m.start(), m.end()] for m in rx.finditer(s)]
        if spans:
            find[i] = spans
        # Match at every position for the pattern the reader calls with a pos, at 0 for the rest.
        at = [[k, m.end()] for k in (range(len(s) + 1) if name == "NegationLabel" else (0,)) if (m := rx.match(s, k))]
        if at:
            match[i] = at
        if rx.fullmatch(s):
            full.append(i)
        if repl is not None and spans:
            sub[i] = rx.sub(repl, s)
        n = len(s)
        got = []
        for p, e in ((1, n), (0, n // 2), (2, n - 2)):
            if 0 <= p <= e <= n and (m := rx.search(s, p, e)):
                got.append([p, e, m.start(), m.end()])
        if got:
            pos[i] = got
    out[name] = {"find": find, "match": match, "full": full, "sub": sub, "pos": pos}

data = json.dumps({"strings": strings, "patterns": out}, ensure_ascii=False, separators=(",", ":")).encode()
with open(HERE / "cases.json.gz", "wb") as f:
    f.write(gzip.compress(data, mtime=0))
print("cases.json.gz:", len(PATTERNS), "patterns,", len(strings), "strings,",
      sum(len(v["find"]) + len(v["match"]) + len(v["full"]) + len(v["sub"]) + len(v["pos"]) for v in out.values()), "non-empty answers")
