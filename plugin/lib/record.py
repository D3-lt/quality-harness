#!/usr/bin/env python3
"""The record grammar: how a gate finds a `## ` section, which fence under
`## Acceptance` is the runnable one, how that fence is normalized, and how it is
hashed. One definition, loaded by every gate that reads records.

Shared since 2026-09-11 (ADR-045). Until then these functions were COPIED into
the gates — `sections_of` five times, `normalize_acceptance` three times,
`acceptance_digest` twice — and one copy had drifted: `adr-next` carried a
`sections` with no code-fence toggle, so a task whose Acceptance fence held a
line beginning `## ` read as two sections there and one everywhere else. Its
digest then differed from the one `adr-verify` wrote, and a verified task read as
unverified with nothing said.

The fence OPENER was the same class one step further in (ADR-045 T3): three
regexes in three gates — `bash|sh|shell` in adr-verify, `bash` in adr-lint's
digest path, a bare ```bash\\n in adr-next — so a task written with ```sh was run
and recorded by the writer, then never digest-checked by the verifier, whose
narrower opener found no fence and skipped the check in silence. `acceptance_fence`
is that opener, once — and since T10 it is a view of the same fence grammar the
section walk uses, not a second regex over the same characters.

ADR-011 rejected "one shared grammar module" because a file under `plugin/bin/`
grows a standalone forwarder and is read as a gate by the package tests.
`plugin/lib/fence.py` (2026-09-06) is the idiom that avoids both: `lib/` is not
`bin/`, the forwarders leave it at the plugin root, and each gate resolves it from
`os.path.realpath(__file__)` — never from `PATH` or cwd, so a forwarder run reads
the grammar of the install it forwards to. This file is loaded the same way.

Why the bodies are exactly adr-lint's: `adr-lint` refuses a `done` row whose
`acceptance-sha256:` does not match its own digest of the fence, `adr-verify`
writes that digest, and `adr-next` decides DONE by it (ADR-010, ADR-020). The
bytes `normalize_acceptance` returns are unchanged from every copy, so no
existing evidence row changes meaning.
"""
import ast
import base64
import fnmatch
import hashlib
import json
import os
import re
import subprocess
import unicodedata
import stat
from functools import lru_cache
import urllib.parse
from pathlib import Path
from collections import namedtuple

# A gate a hook starts hidden has no console, and every console program it starts
# (git, bash) then gets a console window of its own, which Windows Terminal opens as a
# tab that flashes for a moment (reported on 3.1.0, 2026-09-28). Every subprocess call
# in the gates passes this; it is empty off Windows. 0x08000000 is CREATE_NO_WINDOW.


def no_window(platform):
    """The keyword arguments that start a child with no console window on `platform`."""
    return {"creationflags": 0x08000000} if platform == "nt" else {}


NO_WINDOW = no_window(os.name)


def git_read_env():
    """The environment for a git child that only reads. A plain `git status` rewrites .git/index when a tracked
    file's stat changed, holding .git/index.lock while it does, and an agent's own `git add` then fails on it;
    GIT_OPTIONAL_LOCKS=0 stops that. The plugin never needs a read to write the index. Not for a git child that
    writes, and not for a child that is not git."""
    return {**os.environ, "GIT_OPTIONAL_LOCKS": "0"}


# ADR-117 T2: every log row adr-verify writes leaves a receipt, and adr-lint refuses an uncommitted row no receipt names.
# The receipts live where the hooks keep the check ledgers (`stateDir` in plugin/scripts/event-log.mjs), because that is
# the directory ADR-117 T1's ledger guard refuses an agent's writes into: `<absolute git dir>/quality-harness`, and under
# QUALITY_HARNESS_STATE_DIR that root joined with the first 16 hex of the sha256 of that path, one place per repository.
# tests/log-receipts.test.mjs compares this answer with the hooks' own.
RECEIPTS_NAME = "receipts.jsonl"
LOG_ROW_START_RE = re.compile(r"^- \d{4}-\d{2}-\d{2} · ")


def _repository_place(start):
    """(the repository's own state directory, `start`'s path inside the repository), or None when git cannot say."""
    directory = start if os.path.isdir(start) else os.path.dirname(os.path.abspath(start))
    try:
        r = subprocess.run(["git", "-C", directory, "rev-parse", "--absolute-git-dir", "--show-prefix"],
                           capture_output=True, text=True, timeout=10, encoding="utf-8", errors="replace",
                           env=git_read_env(), **NO_WINDOW)
    except Exception:
        return None
    lines = r.stdout.split("\n")
    if r.returncode != 0 or len(lines) < 2 or not lines[0].strip():
        return None
    own = os.path.join(os.path.realpath(lines[0].strip()), "quality-harness")
    inside = lines[1].strip() + ("" if os.path.isdir(start) else os.path.basename(start))
    return own, inside


def _rooted(own):
    root = os.environ.get("QUALITY_HARNESS_STATE_DIR")
    return os.path.join(os.path.abspath(root), hashlib.sha256(own.encode("utf-8")).hexdigest()[:16]) if root else own


def state_dir(start):
    """The state directory of the repository holding `start`, as the hooks name it, or None when git cannot say."""
    place = _repository_place(start)
    return _rooted(place[0]) if place else None


def receipt_digest(row):
    """What a receipt names a log row by: the sha256 of the row as written, without its surrounding whitespace."""
    return hashlib.sha256(row.strip().encode("utf-8")).hexdigest()


def write_receipts(task, block, now, timing=None):
    """Append a receipt for each log row in `block` to the state directory of `task`'s repository.

    Returns what went wrong, as text, or None. Outside a repository nothing is written: there is no committed file
    there for a row to be missing from, so adr-lint accuses nothing either (ADR-005)."""
    rows = [ln for ln in block.split("\n") if LOG_ROW_START_RE.match(ln.strip())]
    place = _repository_place(str(task)) if rows else None
    if not place:
        return None
    directory = _rooted(place[0])
    try:
        os.makedirs(directory, exist_ok=True)
        with open(os.path.join(directory, RECEIPTS_NAME), "a", encoding="utf-8", newline="\n") as out:
            for index, row in enumerate(rows):
                receipt = {"task": place[1], "sha256": receipt_digest(row), "at": now}
                if index == 0 and timing is not None:
                    receipt["timing"] = timing
                out.write(json.dumps(receipt, separators=(",", ":")) + "\n")
    except OSError as error:
        return f"{os.path.join(directory, RECEIPTS_NAME)}: {error.strerror or error}"
    return None


def receipt_digests(task):
    """The row digests the receipts name for `task`, or None when it could not look.

    Read from the state directory and, under a state root, from the repository's own as well: a probe lints a
    repository under a root of its own, and the receipts its owner's adr-verify wrote are in the repository. An absent
    file is no receipts, never could-not-look, or deleting it would switch the rule off. A receipt is matched by its
    row's digest alone, so a task moved after its rows were written keeps them; `task` is for the reader."""
    place = _repository_place(str(task))
    if not place:
        return None
    found = set()
    for directory in dict.fromkeys([_rooted(place[0]), place[0]]):
        try:
            with open(os.path.join(directory, RECEIPTS_NAME), encoding="utf-8", errors="replace") as source:
                lines = source.read().split("\n")
        except FileNotFoundError:
            continue
        except OSError:
            return None
        for line in lines:
            try:
                receipt = json.loads(line)
            except ValueError:
                continue
            if isinstance(receipt, dict) and isinstance(receipt.get("sha256"), str):
                found.add(receipt["sha256"])
    return found

__all__ = [
    "header_lines",
    "sections_of",
    "NO_WINDOW",
    "git_read_env",
    "state_dir",
    "receipt_digest",
    "write_receipts",
    "receipt_digests",
    "RECEIPTS_NAME",
    "section_span",
    "repeated_headings",
    "unterminated_fence",
    "fence_safe",
    "acceptance_fence",
    "first_fence_line",
    "normalize_acceptance",
    "acceptance_digest",
    "split_lines",
    "TEST_HASH_REQUIRED_FROM",
    "TEST_LOCK_FIELD",
    "TEST_LOCK_FIELD_ANON",
    "tests_table_rows",
    "gfm_table_scan",
    "gfm_data_rows",
    "gfm_rows",
    "GfmRow",
    "gfm_table_cells",
    "gfm_table_rows",
    "vlog_has_test_lock",
    "vlog_has_red",
    "first_red_lock_suffix",
    "lock_suffix_for_run",
    "lock_snapshot_suffix",
    "moved_lock_bodies",
    "lock_hasher",
    "LOCK_HASHERS",
    "lock_findings",
    "lock_blocks_done",
    "vlog_row_is_lock_snapshot",
    "body_digest",
    "declared_check",
    "RECORD_FILE_RE",
    "TASK_SHAPED_RE",
    "DATE_SHAPED_RE",
    "number_id",
    "first_number_id",
    "title_line",
    "record_file_number",
    "record_id",
    "references_in",
    "first_reference",
    "read_regular",
    "read_record_text",
    "NotARegularFile",
    "NotText",
    "regular_file_problem",
    "recognised_as_record",
    "record_placement",
    "record_discriminators",
    "corpus_eligible",
    "under_uninteresting_directory",
    "UNINTERESTING_DIRECTORY",
]


_HEADING = re.compile(r"^## (.+?)\s*$")

# THE ONE FENCE GRAMMAR (ADR-045 T10). A fence line is a run of three or more
# backticks or tildes at the start of a line, after any leading blanks — the
# blanks because adr-verify's excerpts are two spaces in and the walk has read
# them as fences since it existed. CommonMark's two markers, both. What follows
# the marker is the info string on an opener and must be blank on a closer; a
# fence closes only on the SAME marker character at AT LEAST the opening length,
# so an inner ```bash inside a ```` fence is text, not a fence, and a ~~~ never
# closes a ```. A backtick opener whose info string contains a backtick is not
# an opener (CommonMark: that line is inline code).
#
# Until T10 there were two grammars for the same three characters: the section
# walk toggled on any line whose first non-blank characters were ```, and the
# runnable opener was an UNANCHORED regex over the section text, so `prose ```bash`
# was runnable, a ````bash opener matched from its second backtick, an inner
# ```bash inside a four-backtick fence ran, and a ``` inside the command ended the
# body mid-line (measured 2026-09-11: `echo '```'` ran as `echo '`). One grammar
# now, and every view below — headings, spans, repeats, the open fence, the
# runnable body, the line a writer must neutralise — is a view of it.
_FENCE = re.compile(r"^(?P<indent>[ \t]*)(?P<marker>`{3,}|~{3,})(?P<rest>.*)$")

# The runnable fence under `## Acceptance`, whatever the author spelled the
# language: `bash`, `sh` or `shell`, optional trailing whitespace, and nothing
# else on the opener line. `sh` and `shell` are reasonable things to type and the
# fence runs through bash either way; refusing them bought nothing and cost a
# reader a minute of guessing (docs/BACKLOG.md §70). `bash` stays first because
# it is what the template says. Backticks only: a ~~~bash fence is a fence to the
# walk and never runnable, and adr-lint names it. Exactly these bytes, so a
# label with an attribute (```bash title=x) or a capital (```BASH) is not
# runnable and is reported rather than run.
_RUNNABLE_INFO = re.compile(r"(?:bash|sh|shell)[ \t]*$")


def _fence_opened(line):
    """`(marker_char, length)` if `line` opens a fence, else None."""
    m = _FENCE.match(line)
    if not m:
        return None
    marker, rest = m.group("marker"), m.group("rest")
    if marker[0] == "`" and "`" in rest:
        return None
    return marker[0], len(marker)


def _fence_closes(line, opened):
    """Whether `line` closes a fence opened with `opened` = `(marker_char, length)`.

    The closer rest is ASCII space and tab only — the same bytes `_RUNNABLE_INFO`
    allows after a language label. `.strip()` also treats NEL, NBSP and the
    other Unicode whitespace as nothing, so a raw NEL after ``` closed a fence
    that T11 says is still one line (ADR-045 T12).
    """
    m = _FENCE.match(line)
    return (m is not None and m.group("marker")[0] == opened[0]
            and len(m.group("marker")) >= opened[1] and re.fullmatch(r"[ \t]*", m.group("rest")))


def unfenced_lines(lines):
    """The lines of a section that are not inside a code fence.

    A section's entries are its top-level `- ` lines; a fenced block inside it —
    the quoted output adr-verify itself appends on a red run — is text. A fence
    that printed `  - <problem>` on failure put three "log entries" into a log
    that adr-lint then refused, a tool-written log nobody may edit (reported
    2026-09-23 from a Rust corpus). Same fence grammar as `_sections`, so what
    one walk skips the other skips too.
    """
    return [line for _index, line in unfenced_numbered(lines)]


def unfenced_numbered(lines, document=False):
    """`(index, line)` for each line of `lines` outside a code fence: `unfenced_lines` with
    each line's position kept, for a reader that must know where a line sits (ADR-087).

    `document` says `lines` are a whole document's, so a leading frontmatter block is delimited
    before any fence is scanned and a fence marker inside a YAML value opens nothing (ADR-092
    Decision 8). A section's lines are never a document: a log section opening with a `---` rule
    keeps its fenced example hidden."""
    out, fence = [], None
    head = _frontmatter_close(lines) if document else None
    for index, line in enumerate(lines):
        if head is not None and index <= head:
            out.append((index, line))
            continue
        if fence is None:
            opened = _fence_opened(line)
            if opened:
                fence = opened
                continue
            out.append((index, line))
        elif _fence_closes(line, fence):
            fence = None
    return out


def indent_columns(line):
    """The columns a line's leading spaces and tabs fill, a tab advancing to the next multiple of
    four (ADR-092 Decision 8). Four or more make an indented code block, whose text is an example."""
    column = 0
    for char in line:
        if char == " ":
            column += 1
        elif char == "\t":
            column += 4 - column % 4
        else:
            break
    return column


def _sections(text):
    """Every `## ` section of `text` in document order, fence-aware.

    Each item is `(heading, lines, start, body_start, end)`: the heading text,
    the section's lines without their line breaks, the offset of the heading
    line's first character, the offset just past its line break, and the offset
    of the next unfenced `## ` line (or `len(text)`). Offsets index the ORIGINAL
    text, so a writer can splice by them; lines are what a reader compares.

    THE ONE WALK. `sections_of`, `section_span` and `repeated_headings` are views
    of this list, so a reader that finds a section and a writer that rewrites it
    cannot disagree about where it is — adr-verify's entry writer used its own
    regex until ADR-045 T6, and a `## ` line inside a fenced output excerpt ended
    its section early (docs/BACKLOG.md §197).

    A line that opens a fence (`_FENCE`: three or more ``` or ~~~ after any
    leading blanks) starts one, and only a closer of the same marker at least as
    long ends it; a `## ` line inside is text, not a heading — an Acceptance fence
    that writes a task file through a heredoc, or a bash comment beginning `## `,
    is the case. `## ` needs the single space every gate has always required. A
    fence still open at the end of the text is reported by `unterminated_fence`,
    never closed here.

    Lines are split by `split_lines`: `\\r\\n`, `\\r` and `\\n` end a line and
    NOTHING ELSE does. Until ADR-045 T11 this was `str.splitlines()`, which also
    breaks on VT, FF, FS, GS, RS, NEL, LS and PS — so a heading holding one of
    them read as two lines, one of which could be a second heading (a repeated-
    heading block manufactured from one line), and a command holding one was
    hashed with that byte turned into `\\n`, which is not "otherwise preserved".
    """
    return _scan(text)[0]


# The only line breaks this grammar knows. Markdown's are these three; Python's
# `str.splitlines()` adds eight more (VT, FF, FS, GS, RS, NEL, LS, PS) that no
# editor shows as a line break and no gate wants to treat as one (ADR-045 T11).
_LINE_BREAK = re.compile(r"\r\n|\r|\n")


def split_lines(text):
    """`(line, start, end)` for every line of `text`: the line without its break,
    the offset of its first character, and the offset just past its break (or
    `len(text)` for an unterminated last line). Empty text yields nothing; a text
    ending in a break yields no empty line after it — the same lines
    `str.splitlines()` gives for CR/LF input, and only those."""
    pos = 0
    for m in _LINE_BREAK.finditer(text):
        yield text[pos:m.start()], pos, m.end()
        pos = m.end()
    if pos < len(text):
        yield text[pos:], pos, len(text)


@lru_cache(maxsize=16)
def _scan(text):
    """The one walk: `(sections, open_fence)`.

    `sections` is what `_sections` documents. `open_fence` is None when every
    fence closed, else `(line_number, opener_line)` for the fence still open at
    the end of the text — the 1-based line and its text, for a gate that wants to
    name it. Callers do not resolve an open fence: every heading after it is
    text, and a reader that guessed where it should have closed would be reading
    a record that does not exist (ADR-045 T8).
    """
    out, cur, fence, lineno = [], None, None, 0
    # A whole document's frontmatter is delimited before any fence is scanned (ADR-092 Decision 8),
    # so a fence marker inside a YAML value hides no heading below the block.
    # The prefix test only spares a long record without frontmatter a second split.
    block = frontmatter_block(text) if text.startswith(("---", "﻿---")) else None
    head = None if block is None else block[1]
    for line, start, pos in split_lines(text):
        lineno += 1
        if fence is None:
            opened = None if head is not None and lineno <= head + 1 else _fence_opened(line)
            if opened:
                fence = (lineno, line, opened)
        elif _fence_closes(line, fence[2]):
            fence = None
        m = None if fence is not None else _HEADING.match(line)
        if m:
            if cur is not None:
                cur[4] = start
                out.append(tuple(cur))
            cur = [m.group(1), [], start, pos, None]
        elif cur is not None:
            cur[1].append(line)
    if cur is not None:
        cur[4] = len(text)
        out.append(tuple(cur))
    return tuple((name, tuple(lines), start, body, end) for name, lines, start, body, end in out), fence


def unterminated_fence(text):
    """`(line_number, opener_line)` of a code fence that never closes, or None.

    A fence open at the end of a record hides every heading after it — the
    Acceptance a gate would run, the Verification Log it would write into — and
    the walk cannot tell that from a record that ends inside a long example. So
    it is reported, never resolved: adr-lint names the line, adr-verify refuses
    to run or write against the file (ADR-045 T8). The same walk as
    `sections_of`, so the fence this names is the fence that hid the headings.
    """
    open_fence = _scan(text)[1]
    return None if open_fence is None else open_fence[:2]


# Git's merge-conflict markers as `git merge` writes them: seven `<`, `|` or `>`
# followed by a label or nothing, and seven `=` alone (BACKLOG §295 item 7).
_CONFLICT_MARKER = re.compile(r"^(?:(?:<{7}|\|{7}|>{7})(?:[ \t].*)?|={7})$")


def conflict_markers(text):
    """1-based line numbers of unresolved merge-conflict markers, or [].

    A conflicted file holds both sides of a merge at once, so every section the
    walk reads is a mix of two files. An exit-0 row from one side kept a task done
    while the other side said the run failed, and adr-lint PASSed it (BACKLOG §295
    item 7). A Status with `Done` above the marker and `Todo` below read as a done
    claim (item 19). Neither side is evidence until a person resolves the merge.

    A conflict is a hunk: a `<<<<<<<` line and the next `>>>>>>>` after it, so a
    lone `=======` (a setext heading underline) or a lone `>>>>>>>` is not one. A hunk
    shown whole inside a code fence is an example. But a fence opened INSIDE a hunk hid
    every marker after it (Codex review of the first cut), so a hunk counts unless BOTH
    of its ends are fenced. Same fence grammar as `_scan`.
    """
    found, fence, lineno = [], None, 0
    for line, _start, _end in split_lines(text):
        lineno += 1
        marker = _CONFLICT_MARKER.match(line)
        if fence is None:
            opened = _fence_opened(line)
            if opened:
                fence = opened
            elif marker:
                found.append((lineno, line[0], False))
        else:
            if marker:
                found.append((lineno, line[0], True))
            if _fence_closes(line, fence):
                fence = None
    for index, (_n, kind, fenced) in enumerate(found):
        if kind != "<":
            continue
        closing = next((f for f in found[index + 1:] if f[1] == ">"), None)
        if closing is not None and not (fenced and closing[2]):
            return [n for n, _kind, _fenced in found]
    return []

def fence_safe(line):
    """`line` spelled so it can never open or close a fence.

    A line whose first non-blank characters are a fence marker gets a backslash
    before them: `  ```` becomes `  \\````, which Markdown renders as the literal
    characters and this grammar reads as text. For a WRITER that quotes text it
    did not author — adr-verify's excerpt of a failed run's last lines — so the
    quoted output can never toggle the grammar of the record it is written into.
    Measured 2026-09-11: a bound test that printed one ``` line put three fence
    lines into the log; the walk went out of phase, `## Mutation Log` became text,
    and the next entry landed under it with exit 0 (ADR-045 T8).
    """
    m = _FENCE.match(line)
    if not m:
        return line
    return line[:m.end("indent")] + "\\" + line[m.end("indent"):]


# What a reader cannot see, or what moves the terminal: C0 and C1 controls, DEL, the zero-width
# and bidi-control ranges, and the BOM. The same set corpus-text.mjs visiblePath escapes.
_INVISIBLE = re.compile("[\x00-\x1f\x7f-\x9f\U0000200b-\U0000200f\U0000202a-\U0000202e\U00002060-\U00002069\U0000feff]")


def visible(text, keep="\t"):
    """`text` with each invisible or control character written as the escape `\\u{hex}`.

    corpus-text.mjs visiblePath spells it the same way, so one name reads one way in every reader.
    For text a writer quotes but did not author: a failed run's lines put NULs into a task file,
    and git then read the task as binary (BACKLOG §320.2). `keep` names what is left as it is: a tab
    inside a quoted line is layout.
    """
    return _INVISIBLE.sub(lambda m: m.group(0) if m.group(0) in keep else "\\u{%x}" % ord(m.group(0)), text)


# A finding a task raises begins `<task file>: <Tn>: `. Several tasks of one record can raise the same one: every task that
# locks a test says when that lock moved, and a reader paid each copy (the owner, 2026-10-27, after fourteen such lines).
_TASK_FINDING = re.compile(r"(?P<file>[^\s:]+\.md): (?P<task>T\d+): (?P<rest>.+)", re.S)


def grouped_task_findings(messages):
    """`messages` as printed: a finding several tasks raise said once, `T1, T2: <finding>`, where it first came.

    Only the printed form changes; the findings stay one per task for every other reader. A message no task raised, and
    one only one task raised, is printed as it is.
    """
    order, groups = [], {}
    for message in messages:
        match = _TASK_FINDING.fullmatch(message)
        if not match:
            order.append(message)
            continue
        group = groups.get(match["rest"])
        if group is None:
            group = groups[match["rest"]] = {"first": message, "tasks": [], "rest": match["rest"]}
            order.append(group)
        if match["task"] not in group["tasks"]:
            group["tasks"].append(match["task"])
    return [entry if isinstance(entry, str)
            else entry["first"] if len(entry["tasks"]) == 1
            else f"{', '.join(entry['tasks'])}: {entry['rest']}" for entry in order]

def _as_lines(section):
    return section if isinstance(section, list) else [ln for ln, _s, _e in split_lines(section)]


def acceptance_fence(section):
    """The body of the runnable fence in an Acceptance section, or None.

    `section` is the section's text or its lines (what `sections_of` returns).
    The first fence whose opener is backticks labelled `bash`, `sh` or `shell`
    (`_RUNNABLE_INFO`) is the runnable one; its body is every line up to the
    closer that matches it, joined with `\\n`, and `normalize_acceptance` trims the
    blank edges before the digest is taken. Any other fence before it is walked
    OVER, closer to closer, so a ```text example that shows a ```bash line does
    not run, and a fence that never closes has no body (None — the walk reports
    the open fence separately, `unterminated_fence`). The writer (adr-verify),
    the verifier (adr-lint) and the reader (adr-next) find the fence here and
    nowhere else (ADR-045 T3, T10).
    """
    opened, body = None, None
    for line in _as_lines(section):
        if opened is None:
            opened = _fence_opened(line)
            if opened and opened[0] == "`" and _RUNNABLE_INFO.fullmatch(_FENCE.match(line).group("rest")):
                body = []
        elif _fence_closes(line, opened):
            if body is not None:
                return "\n".join(body)
            opened = None
        elif body is not None:
            body.append(line)
    return None


def first_fence_line(section):
    """The first line of `section` that begins a fence, trimmed, or None.

    For a gate that has to SAY what it found when `acceptance_fence` found
    nothing runnable: ```bash title=x, ~~~bash, ```BASH — the whole line, so the
    part that was rejected is the part the author is shown (ADR-045 T9, T10).
    """
    for line in _as_lines(section):
        if _FENCE.match(line):
            return line.strip(" \t")
    return None


def sections_of(text):
    """`## ` sections of a Markdown record: heading → its lines, fence-aware.

    A repeated heading yields the LAST occurrence — the same one `section_span`
    returns, so the two readers cannot select different bodies. A duplicate is
    an authoring defect adr-lint reports (`repeated_headings`) rather than a
    shape this reader resolves; last-wins is documented so that until it is
    fixed every gate at least reads the same body. See `_sections` for the walk
    and what it does to line separators.
    """
    return {heading: list(lines) for heading, lines, _s, _b, _e in _sections(text)}


def header_lines(text):
    """The lines of `text` before its first unfenced `## ` heading, outside any code fence.

    A task file's header block (title, `**Status:**`, `**Depends-on:**`): the lines a field is read from,
    so a `Status:` line inside an Acceptance heredoc, or in a later section's prose, is not the task's
    own (ADR-120 T8). The same walk as `sections_of`, so both agree where the first section starts."""
    sections = _sections(text)
    end = sections[0][2] if sections else len(text)
    return unfenced_lines([line for line, _start, _end in split_lines(text[:end])])


def section_span(text, heading):
    """`(start, body_start, end)` offsets of `## heading` in `text`, or None.

    `start` is the heading line's first character, `body_start` the character
    after its line break, `end` the start of the next unfenced `## ` line or
    `len(text)`. For a writer that must put an entry INTO a section: the same
    fence-aware walk as `sections_of`, the same last-wins on a repeated heading,
    so what it rewrites is what every reader reads.
    """
    span = None
    for name, _lines, start, body_start, end in _sections(text):
        if name == heading:
            span = (start, body_start, end)
    return span


def repeated_headings(text):
    """`## ` headings that appear more than once, in first-seen order.

    A record with two `## Acceptance` sections has two candidate fences and one
    digest; `sections_of` picks the last, and so would every gate — identically,
    but arbitrarily. This names the ambiguity so a gate can report it instead of
    resolving it in silence (ADR-045 T5).
    """
    seen, dup = set(), []
    for heading, _lines, _s, _b, _e in _sections(text):
        if heading in seen and heading not in dup:
            dup.append(heading)
        seen.add(heading)
    return dup


def normalize_acceptance(raw):
    """Canonical Acceptance text — the bytes the digest is taken over.

    CR and CRLF become LF, and only the blank lines adjacent to the Markdown fence
    are removed. Shell-significant indentation, internal blank lines and every
    other byte stay intact — including VT, FF, FS, GS, RS, NEL, LS and PS, which
    are not line breaks to this grammar (`split_lines`, ADR-045 T11) and reach
    the digest as the bytes they are. The writer (`adr-verify`), the verifier
    (`adr-lint`) and the reader (`adr-next`) hash exactly these bytes.
    """
    lines = raw.replace("\r\n", "\n").replace("\r", "\n").split("\n")
    start, end = 0, len(lines)
    while start < end and not lines[start].strip():
        start += 1
    while end > start and not lines[end - 1].strip():
        end -= 1
    return "\n".join(lines[start:end])


def acceptance_digest(command):
    """SHA-256 of the complete normalized Acceptance fence."""
    return hashlib.sha256(command.encode("utf-8")).hexdigest()


# ADR-113 T4: a `--human` sign-off names the Acceptance it approved. adr-verify wrote none, and adr-lint and adr-next
# looked only for the words, so one sign-off covered every later edit of what it approved.
SIGNOFF_DIGEST_RE = re.compile(r" · acceptance-sha256:(?P<digest>[0-9a-f]{64})\s*$")


def signoff_digest(section):
    """What a sign-off is bound to: the digest of the Acceptance's runnable fence where it has one, and of the whole
    section otherwise, since a human-observed Acceptance is a sentence and the sentence is what was approved. `section`
    is the section's text or lines, as `acceptance_fence` takes it; None where there is no section."""
    if section is None:
        return None
    raw = acceptance_fence(section)
    return acceptance_digest(normalize_acceptance(raw if raw is not None else "\n".join(_as_lines(section))))


def signoff_binding(note, current):
    """A sign-off's standing against the current `signoff_digest`, and its note without the digest: `bound`, `stale`
    (taken on another Acceptance, so evidence for none), or `legacy` (no digest: evidence only where the committed file
    already holds it, as a digest-less exit row is)."""
    m = SIGNOFF_DIGEST_RE.search(note)
    if m is None:
        return "legacy", note
    return ("bound" if m.group("digest") == current else "stale"), note[:m.start()]

# --- Record identity (ADR-063) ------------------------------------------------
# A record is its ADR number, or the exact stem of a date-shaped name. The three
# name regexes moved here from adr-lint, so every gate reads one spelling;
# adr-lint imports them. Why a date is a name shape at all, and why a
# `(?:19|20)` year anchor was rejected in both directions, is adr-lint's comment
# above `record_files` and BACKLOG §193.
# ⚠ TWO DIGIT CLASSES, ON PURPOSE (Codex, 2026-09-22, three rounds). A NUMBER is
# read with `[0-9]`: Python's `\d` also matches Unicode digits, so `ADR-٠١٢-x.md` was
# record 12 here and nothing in lifecycle.mjs. An EXCLUSION guard reads any decimal
# digit, as adr-lint always had it, so `003-T٢-plan.md` stays a task and `2026-٠٧-15-x.md` a
# date. `re.ASCII` is not the fix: it also narrows `\s`, and a title `#<NBSP>ADR-012` then
# split the two copies.
# ⚠ AND "ANY DECIMAL DIGIT" IS THIS TABLE, NOT THE RUNTIME'S. Python's `\d` is its own Unicode
# version's Nd and Node's `\p{Nd}` is Node's, so U+11DE0 was a digit to Node 26 (Unicode 17) and not
# to Python 3.14 (Unicode 16): `spec-𑷠-x.md` was a record to one reader only (a gpt-6.1-sol review of
# ADR-092's execution, 2026-10-07, finding 3). Unicode 16.0's Nd ranges, frozen here and spelled the
# same in decision-corpus.mjs's DECIMAL_DIGIT_RANGES; tests/record-definition-parity.test.mjs holds the two
# tables equal. Every digit guard on a name (the spec arm, TASK_SHAPED_RE, DATE_SHAPED_RE, a bare-number
# directory) reads it.
DECIMAL_DIGIT_RANGES = (
    (0x30, 0x39), (0x660, 0x669), (0x6F0, 0x6F9), (0x7C0, 0x7C9), (0x966, 0x96F), (0x9E6, 0x9EF),
    (0xA66, 0xA6F), (0xAE6, 0xAEF), (0xB66, 0xB6F), (0xBE6, 0xBEF), (0xC66, 0xC6F), (0xCE6, 0xCEF),
    (0xD66, 0xD6F), (0xDE6, 0xDEF), (0xE50, 0xE59), (0xED0, 0xED9), (0xF20, 0xF29), (0x1040, 0x1049),
    (0x1090, 0x1099), (0x17E0, 0x17E9), (0x1810, 0x1819), (0x1946, 0x194F), (0x19D0, 0x19D9),
    (0x1A80, 0x1A89), (0x1A90, 0x1A99), (0x1B50, 0x1B59), (0x1BB0, 0x1BB9), (0x1C40, 0x1C49),
    (0x1C50, 0x1C59), (0xA620, 0xA629), (0xA8D0, 0xA8D9), (0xA900, 0xA909), (0xA9D0, 0xA9D9),
    (0xA9F0, 0xA9F9), (0xAA50, 0xAA59), (0xABF0, 0xABF9), (0xFF10, 0xFF19), (0x104A0, 0x104A9),
    (0x10D30, 0x10D39), (0x10D40, 0x10D49), (0x11066, 0x1106F), (0x110F0, 0x110F9), (0x11136, 0x1113F),
    (0x111D0, 0x111D9), (0x112F0, 0x112F9), (0x11450, 0x11459), (0x114D0, 0x114D9), (0x11650, 0x11659),
    (0x116C0, 0x116C9), (0x116D0, 0x116E3), (0x11730, 0x11739), (0x118E0, 0x118E9), (0x11950, 0x11959),
    (0x11BF0, 0x11BF9), (0x11C50, 0x11C59), (0x11D50, 0x11D59), (0x11DA0, 0x11DA9), (0x11F50, 0x11F59),
    (0x16130, 0x16139), (0x16A60, 0x16A69), (0x16AC0, 0x16AC9), (0x16B50, 0x16B59), (0x16D70, 0x16D79),
    (0x1CCF0, 0x1CCF9), (0x1D7CE, 0x1D7FF), (0x1E140, 0x1E149), (0x1E2F0, 0x1E2F9), (0x1E4F0, 0x1E4F9),
    (0x1E5F1, 0x1E5FA), (0x1E950, 0x1E959), (0x1FBF0, 0x1FBF9),
)
DECIMAL_DIGIT = "".join(f"{chr(first)}-{chr(last)}" for first, last in DECIMAL_DIGIT_RANGES)
RECORD_FILE_RE = re.compile(r"^(?:adr[-_]?)?(\d{1,4})[-._]", re.I)
# The same shape, read as a NUMBER: ASCII digits only, for `record_id`.
_RECORD_NUMBER = re.compile(r"^(?:adr[-_]?)?([0-9]{1,4})[-._]", re.I)
# `003-T2.md`, `003-T2-plan.md` — a task file, or a record with a slug of `t2`.
# `\Z`, never `$`, on a name: `$` also matches before a final line feed, which JS's does not.
TASK_SHAPED_RE = re.compile(rf"^(?:adr[-_]?)?[{DECIMAL_DIGIT}]{{1,4}}[-._]T[{DECIMAL_DIGIT}]+(?:[-._]|\Z)", re.I)
# `2026-07-12-x.md` in every separator and width — a dated note, or an ADR-2026.
# ⚠ The owner KEPT this shape on 2026-09-22, so a four-digit number with a
# numeric slug (`0012-3-tier-cache.md`) is date-shaped too, and is a stem
# (ADR-063 Risks). A title `# ADR-12` still gives it 12.
DATE_SHAPED_RE = re.compile(rf"^[{DECIMAL_DIGIT}]{{4}}[-_.][{DECIMAL_DIGIT}]{{1,2}}[-_.]")
# A reference that is nothing but a date, `(2026-07-12)` beside a path: a date,
# never the name of a record.
_BARE_DATE = re.compile(r"[0-9]{4}[-_.][0-9]{1,2}[-_.][0-9]{1,2}")
_TITLE_TASK = re.compile(r"^﻿?#\s*(?:Task\s+)?ADR[-_]?[A-Za-z0-9._-]*-T[0-9]+", re.I)
_TITLE_ADR = re.compile(r"^﻿?#\s*ADR[-_ ]?(?P<rest>[0-9].*)$", re.I)
_TITLE_NUMBER = re.compile(r"([0-9]{1,4})(?![0-9])")
_HEADING_LINE = re.compile(r"^﻿?#\s")
# The numbered token every retire-check spelling already used: `ADR-12`, `ADR012`.
_FIRST_NUMBER = re.compile(r"(?<!\w)ADR-?([0-9]+)(?!\w)", re.I)
# A numbered REFERENCE keeps adr-retire-check's receipt rule, hyphen required, so
# `ADR-012-T3` and `ADR-012/…` still name record 12.
_NUMBERED_REF = re.compile(r"(?<![A-Za-z0-9_])ADR-([0-9]+)(?![A-Za-z0-9_])", re.I)
# A stem reference is a run of the characters a record's filename is made of, split
# at either path separator (CLAUDE.md §7). Backticks, spaces and parentheses end it.
_REF_CHUNK = re.compile(r"[A-Za-z0-9._/\\-]+")
_REF_SEPARATOR = re.compile(r"[/\\]")
# lifecycle's `looksLikeRecord` content test (BACKLOG §55), in Python.
# The two headings matched letter by letter, and the word's end as JS's `\b` ends it (an ASCII word
# character may not follow): `re.I` let `## Decıſıon` make a record here and nowhere else, and
# Unicode `\b` refused `## Decisioné` where lifecycle's `readsAsRecord` admits it (the Codex round of
# 3.1.6, the class of finding 5). `re.A` is not used, because it would narrow `\s` as well.
# A heading is ONE line (ADR-092 Decision 1): the gap after `##` is whitespace that is not a line
# break, so `##` alone on a line followed by `Decision` is no heading, as `_sections` reads it.
_RECORD_SECTION = re.compile(r"^##[^\S\r\n]+(?:[Cc][Oo][Nn][Tt][Ee][Xx][Tt]|[Dd][Ee][Cc][Ii][Ss][Ii][Oo][Nn])(?![A-Za-z0-9_])", re.M)

# ADR-074: one reading of a record's Status, shared by every Python reader and pinned
# to lifecycle.mjs's by tests/status-reading.test.mjs. The label is any form lifecycle
# already accepts (`**Status:**`, `Status:`, `**Status**:`); every `*`, `_` and
# backtick is removed from the value wherever it stands (ADR-063's rule); and the kind
# is a LOOKUP of the run of letters and digits the value STARTS with, never a
# case-insensitive regex: Python's and JS's case folding and word ends differ
# (`Wıthdrawn`, `Acceptedé`), and a lookup has no folding to differ in. The run must
# start the value: `**Status：** Accepted` (a fullwidth colon, BACKLOG §293's X1) was
# undecided in every reader before this rule, and skipping its colon made it govern.
# ONE label, here and in lifecycle.mjs alike (the /code-review of this batch, 2026-09-29): a colon
# is required — `Status:`, `**Status:**`, `**Status**:` — so a prose line such as `Status codes
# from the API …` is not a Status; the word is matched letter by letter, because Python's `re.I`
# folds `ſtatus` to `status` and JS's `/i` does not; it is matched one line at a time, outside code
# fences (`record_status`), so a fenced example never overrules the record's own line.
# The value may be empty: a bare `Status:` is the record's first label, with nothing written after
# it, so the record is undecided — not a line to skip so a later label or a `## Status` section can
# govern instead (the Codex round of 3.1.6, finding 2). `Status: ` with a trailing space already read so.
# Indented by at most three spaces: four, or a tab, make an indented code block, whose `Status:` is an
# example, as the MADR 2 bullet's is below (the owner, 2026-10-07: nothing found along the way is left open).
_STATUS_LINE = re.compile(r"^ {0,3}\*{0,2}[Ss][Tt][Aa][Tt][Uu][Ss](?::\*{0,2}|\*{0,2}:)[ \t]*([^\r\n]*)$")
# ADR-087 T2: MADR 2's list-item Status, `* Status: accepted` or `- Status: accepted`, is the same
# label after a bullet, read only above the record's first unfenced `## ` heading; below it a bullet is
# body text. An inline label anywhere still wins, and a bullet wins over a `## Status` section.
# decision-corpus.mjs's STATUS_BULLET is the same pattern.
# Indented by at most three spaces: four, or a tab, make an indented code block, whose
# `- Status: accepted` is an example (a gpt-6.1-sol review of ADR-087, finding 2).
_STATUS_BULLET = re.compile(r"^ {0,3}[*-][ \t]+\*{0,2}[Ss][Tt][Aa][Tt][Uu][Ss](?::\*{0,2}|\*{0,2}:)[ \t]*([^\r\n]*)$")
# The only whitespace at a value's edges, in both languages: exactly what `str.strip()` and JS
# `trim()` BOTH remove, so a no-break space after the label reads as it did at ebfaee0 (the React SPA corpus
# at 084d925: leaving it out made a governing record undecided, invisibly), while the two they
# disagree on stay in the value in both — a byte-order mark (only `trim`) and `\x1c`-`\x1f`,
# `\x85` (only `strip`) — so one record still gets one reading.
_EDGE_SPACE = "".join(map(chr, (0x20, 0x09, 0x0A, 0x0B, 0x0C, 0x0D, 0xA0, 0x1680, *range(0x2000, 0x200B),
                                0x2028, 0x2029, 0x202F, 0x205F, 0x3000)))
# Where a record is kept, for a file admitted by its content (ADR-074 T3, the owner, 2026-09-29):
# a directory named `adr`/`decisions`, or an archive of one. decision-corpus.mjs's RECORD_DIRECTORY is
# this pattern, so adr-lint and the corpus readers look in the same places.
# ASCII case folding only: `re.I` alone folds `ı` and `ſ` into `i` and `s`, which JS's `/i` does not,
# so `decıſıons/` was a record directory here and nowhere else (the Codex round of 3.1.6, finding 5).
# `\Z`, never `$`: `$` also matches before a final line feed, so a directory named `adr<LF>` was a
# record directory here and not in lifecycle.mjs (a gpt-6.1-sol review of ADR-092's execution, finding 4).
_RECORD_DIRECTORY = re.compile(r"^(?:adrs?|decisions?)(?:[-_]archived?s?)?\Z|^archives?[-_](?:adrs?|decisions?|records?)\Z", re.I | re.A)
_STATUS_MARKUP = re.compile(r"[*_`]")
_STATUS_RUN = re.compile(r"[^\W_]+")
# ADR-087 adds `active`: four public corpora write it for a record in force (public/swift-adrs,
# public/active-status-adr, public/frontmatter-adr, public/small-active-adr; measured 2026-10-06),
# and the owner accepted it as a status in every form, not only frontmatter.
_STATUS_KINDS = {
    "accepted": "governing", "active": "governing",
    "proposed": "pending", "draft": "pending",
    "superseded": "graveyard", "withdrawn": "graveyard", "rejected": "graveyard", "deprecated": "graveyard",
}
# ADR-087 T1: a leading YAML frontmatter block — the text's first line is `---` (after a byte-order
# mark, with trailing blanks), and the block ends at the next `---` or `...` line. An unclosed block is
# not one. decision-corpus.mjs's `frontmatterBlock` is the same rule.
_FRONTMATTER_OPEN = re.compile("﻿?---[ \t]*")
_FRONTMATTER_CLOSE = re.compile(r"(?:---|\.\.\.)[ \t]*")
# Inside the block only, a value wholly inside one pair of `"` or `'` is read without them, and a
# ` #` comment after the value is dropped: YAML's quoting, which MADR 4's template writes
# (`status: "accepted"`). Outside the block a quote is part of the value (ADR-087 F-2).
_FRONTMATTER_QUOTED = re.compile(r"""(?:"([^"]*)"|'([^']*)')(?:[ \t]+#[^\r\n]*)?""")
_FRONTMATTER_COMMENT = re.compile(r"[ \t]+#[^\r\n]*$")


def frontmatter_block(text):
    """ADR-087 T1: `(first, last)`, the 0-based line indices of a leading frontmatter block's
    opening and closing `---` lines, or None when the text has no closed block at its top."""
    last = _frontmatter_close([line for line, _start, _end in split_lines(text)])
    return None if last is None else (0, last)


def _frontmatter_close(lines):
    """The 0-based index of the line closing a leading frontmatter block in `lines`, or None: the
    one rule `frontmatter_block` and the fence walk share."""
    if not lines or not _FRONTMATTER_OPEN.fullmatch(lines[0]):
        return None
    for index in range(1, len(lines)):
        if _FRONTMATTER_CLOSE.fullmatch(lines[index]):
            return index
    return None


def _frontmatter_value(value):
    """A frontmatter value as YAML writes it, without its one enclosing quote pair or a trailing
    ` #` comment (ADR-087 F-2). A value starting with `{` or `<` is left for the lookup to find no
    word in, so a template placeholder stays undecided."""
    value = value.strip(_EDGE_SPACE)
    quoted = _FRONTMATTER_QUOTED.fullmatch(value)
    if quoted:
        return quoted.group(1) if quoted.group(1) is not None else quoted.group(2)
    return _FRONTMATTER_COMMENT.sub("", value)


def number_id(number):
    """The id of record `number`, spelled the way every gate prints it: `ADR-012`."""
    return f"ADR-{int(number):03d}"


def first_number_id(text, skip_dates=False):
    """The first `ADR-N` token in `text` as an id, or None.

    `skip_dates` is for a HEADING only: `# ADR-2026-07-15: X` is a dated title, and
    reading it as ADR-2026 gave a dated record's obligations to a record that does
    not exist (Codex, 2026-09-22, round 4; BACKLOG §66's rule). A filename or a path
    keeps the token rule this gate always used, because narrowing it there moved
    `notes-ADR-0001-12-factor.txt` out of ADR-001's sealed unit (round 5)."""
    for found in _FIRST_NUMBER.finditer(text):
        if not (skip_dates and DATE_SHAPED_RE.match(text[found.start(1):])):
            return number_id(found.group(1))
    return None


def title_line(text):
    """The first `# ` heading line of a record's text, or None: outside a leading frontmatter block
    and outside every fence (ADR-092 Decision 13), so a YAML comment or a fenced `# ADR-…` example
    never decides a record's identity. adr-lint's title reading is this one; lifecycle.mjs's
    `titleLine` mirrors it."""
    lines = [line for line, _start, _end in split_lines(text)]
    head = _frontmatter_close(lines)
    for index, line in unfenced_numbered(lines, document=True):
        if head is not None and index <= head:
            continue
        if _HEADING_LINE.match(line):
            return line
    return None


def record_id(name, title=None):
    """A record's identity by ADR-063's rule: `ADR-NNN`, a dated stem, or None.

    `name` is a file name (`x.md`) or a directory name. `title` is the file's first
    `# ` line (`title_line`), or None. In order: a title `# ADR-N…` that is not
    task-shaped and whose number is not itself date-shaped gives N; otherwise a
    name that is `DATE_SHAPED_RE` is its exact stem, never mined for a number;
    otherwise a name matching `RECORD_FILE_RE` that is not task-shaped gives its
    number. Anything else has no identity by name, which is not the same as not
    being a record: the caller decides what to say about it.
    """
    if title is not None and not _TITLE_TASK.match(title):
        found = _TITLE_ADR.match(title)
        if found and not DATE_SHAPED_RE.match(found["rest"]):
            number = _TITLE_NUMBER.match(found["rest"])
            if number:
                return number_id(number.group(1))
    is_markdown = name.lower().endswith(".md")
    stem = name[:-len(".md")] if is_markdown else name
    # A directory or attachment name has no `.md` to supply the separator
    # RECORD_FILE_RE needs after the number, so `ADR-001` reads as a bare number.
    shaped = name if is_markdown else f"{name}."
    if DATE_SHAPED_RE.match(shaped):
        return stem
    if TASK_SHAPED_RE.match(stem):
        return None
    found = _RECORD_NUMBER.match(shaped)
    return number_id(found.group(1)) if found else None


def record_file_number(name):
    """The number a record file's NAME gives, as adr-lint and adr-next both enumerate a corpus.

    `ADR-NNN-slug.md` and `NNN-slug.md` give NNN. False when the name gives none. None when the shape is
    ambiguous (a task-shaped `003-T2-plan.md`, or a date-shaped `2026-07-12-x.md`, whose year is no record
    number) and only the file's title can settle it. Callers compare with `is False` and `is None`: 0 is a number."""
    found = RECORD_FILE_RE.match(name)
    if not found:
        return False
    if TASK_SHAPED_RE.match(name[:-len(".md")]) or DATE_SHAPED_RE.match(name):
        return None
    return int(found.group(1))


def references_in(text):
    """Every record a piece of prose names, in the order it names them:
    `ADR-NNN` ids and dated stems, each once.

    A stem is named only as a whole token or a whole path component, after
    trailing punctuation and a `.md` suffix are stripped, so `…-defer` is never
    read out of `…-defer-flock`. A date-shaped token that names no record (a
    `(2026-07-12)` beside a path) is returned too; `first_reference` skips it.
    The ORDER is what lets a supersession name its replacement: the first
    reference, not whichever one happens to exist.
    """
    ordered = []
    for name, _explicit in _references(text):
        if name not in ordered:
            ordered.append(name)
    return ordered


def _references(text):
    """`(name, explicit)` for each reference in text order. `explicit` is a name
    written as a file or a path (`x.md`, `docs/adr/x`), as opposed to a bare token."""
    found = [(match.start(), number_id(match.group(1)), True) for match in _NUMBERED_REF.finditer(text)]
    for chunk in _REF_CHUNK.finditer(text):
        offset = chunk.start()
        pathlike = bool(_REF_SEPARATOR.search(chunk.group()))
        for raw in _REF_SEPARATOR.split(chunk.group()):
            part = raw.rstrip(".,;:)")
            filename = part.lower().endswith(".md")
            if filename:
                part = part[:-len(".md")].rstrip(".,;:)")
            if part and DATE_SHAPED_RE.match(part):
                found.append((offset, part, filename or pathlike))
            offset += len(raw) + 1
    return [(name, explicit) for _offset, name, explicit in sorted(found, key=lambda item: item[0])]


def first_reference(text):
    """The record a `superseded by …` names: its first reference that is not a
    bare prose date, or None. Taking the first is the point — `superseded by
    ADR-999 (see ADR-002)` names ADR-999, and must not pass because ADR-002
    exists. A date written as a file or a path (`docs/adr/2026-07-15.md`) is a
    record's name, not prose, so it is not skipped (Codex, 2026-09-22)."""
    for name, explicit in _references(text):
        if explicit or not _BARE_DATE.fullmatch(name):
            return name
    return None


# ADR-092: ONE DEFINITION OF A RECORD. adr-lint asks it for its verdict and its not-recognised
# message, and every other Python corpus reader for what it counts; lifecycle.mjs's
# `recognisedAsRecord` is its only mirror, held to it by tests/fixtures/record-recognition.json.
#
# No file under a directory named `templates` is a record, by either arm (the owner, 2026-10-07).
_TEMPLATES_DIRECTORY = re.compile(r"templates", re.I | re.A)
# The spec name arm. `re.I` folds `ſpec` to `spec`, and the digit is any in DECIMAL_DIGIT_RANGES;
# lifecycle reproduces both by hand (ADR-092 Decision 5).
_SPEC_NAME = re.compile(rf"spec[-_]?[{DECIMAL_DIGIT}]", re.I)
# A bare run of decimal digits (`2024/`): a year, never another record's own directory.
_BARE_NUMBER = re.compile(rf"[{DECIMAL_DIGIT}]+")
# The content arm's exact label, the line this plugin's template writes (BACKLOG §141).
_BOLD_STATUS = re.compile(r"\*\*Status:\*\*")
# plugin/scripts/uninteresting.mjs's UNINTERESTING_DIRECTORY, in Python: fixture and generated trees
# no record of the repository lives under. ASCII folding only, as JS's `/i` without `u` folds, and
# JS's `.` stops at the four line terminators it knows.
UNINTERESTING_DIRECTORY = re.compile(
    r"(?:node_modules|vendor|target|dist|build|coverage|__pycache__|__snapshots__|fixtures?|testdata"
    r"|golden(?:[-_][^\n\r  ]*)?)", re.I | re.A)


def _relative_to(path, base):
    try:
        return Path(path).relative_to(base)
    except ValueError:
        return None


def _listed_relative(path, root):
    """`path` as listed, relative to `root`: through the real path of the directory it is listed
    in, then as spelled against the root as spelled, then against the root's real path; None when
    the listing is not under the root at all."""
    absolute = Path(os.path.abspath(path))
    try:
        real_root = Path(os.path.realpath(root))
        through_directory = Path(os.path.realpath(absolute.parent)) / absolute.name
    except OSError:
        real_root = through_directory = None
    for candidate, base in ((through_directory, real_root), (absolute, Path(os.path.abspath(root))),
                            (absolute, real_root)):
        if candidate is not None and base is not None:
            found = _relative_to(candidate, base)
            if found is not None:
                return found
    return None


def _spelled_relatives(path, root):
    """`path` exactly as spelled, relative to `root` as spelled and to the root's real path: no link
    on the way to it is resolved, so a `templates` directory that is a link to `docs/adr` is still
    `templates` here (a gpt-6.1-sol review of ADR-092's execution, finding 2). `_listed_relative`
    resolves the file's directory first, which erased that component."""
    absolute = Path(os.path.abspath(path))
    bases = [Path(os.path.abspath(root))]
    try:
        bases.append(Path(os.path.realpath(root)))
    except OSError:
        pass
    found = (_relative_to(absolute, base) for base in bases)
    return [relative for relative in found if relative is not None]


def record_placement(path, root):
    """Where a file sits, for the question "is it kept where records are" (ADR-092 Decision 2).

    Its real path relative to the real root; when the real path leaves the root (a link to a file
    outside the repository), the path as listed relative to the root; with no root, the path's own
    components. One rule however the path is spelled: adr-lint read a relative and an absolute
    spelling of one link differently, and the absolute one saw a `tasks` ancestor of the
    repository itself (ADR-092 finding 1)."""
    path = Path(path)
    if root is None:
        return path
    try:
        placed = _relative_to(Path(os.path.realpath(path)), Path(os.path.realpath(root)))
    except OSError:
        placed = None
    if placed is not None:
        return placed
    listed = _listed_relative(path, root)
    return listed if listed is not None else path


def _kept_where_records_are(directories, name):
    """Whether a file named `name` whose directories are `directories` is kept where records are:
    under a directory `_RECORD_DIRECTORY` names, never under `tasks/`, and not inside another
    record's own directory below it (`docs/adr/ADR-132/GAPS.md` is a note beside record 132, and a
    `## Status` section in it made it a record to adr-lint; an outside probe run, 2026-10-07). A
    record's own directory is one ADR-063 gives an identity; a bare number (`2024/`) is a year, not
    one. The file's OWN folder is not another record's: `0002-x/0002-x.md`, the record-in-folder
    layout, is kept, as it was before the rule (ADR-092 T2 found the rule dropping it)."""
    if "tasks" in (part.lower() for part in directories):
        return False
    own = record_id(name)
    for index, part in enumerate(directories):
        if _RECORD_DIRECTORY.match(part) and not any(
                _another_records_directory(below, own) for below in directories[index + 1:]):
            return True
    return False


def _another_records_directory(directory, own):
    """Whether `directory` is a record's own directory, and not the one whose identity is `own`."""
    # The frozen digit table, not `isdecimal` (this runtime's Unicode): a run of decimal digits as
    # lifecycle.mjs reads it.
    found = None if _BARE_NUMBER.fullmatch(directory) else record_id(directory)
    return found is not None and found != own


def record_discriminators(text):
    """`(bold, heading)`: whether the text has a line-start `**Status:**` and a `## Context` or
    `## Decision` heading, each read only outside every fence of the whole document (ADR-092
    Decision 12), so a fenced example of a record's shape supplies neither."""
    bold = heading = False
    for _index, line in unfenced_numbered([line for line, _start, _end in split_lines(text)], document=True):
        bold = bold or bool(_BOLD_STATUS.match(line))
        heading = heading or bool(_RECORD_SECTION.match(line))
        if bold and heading:
            break
    return bold, heading


def recognised_as_record(path, text, root):
    """ADR-092 Decision 1: `(recognised, status_value, kept, arm)` for a file and its text.

    Not a record, by either arm, when a `templates` directory is on its path as listed, as spelled
    (no link resolved) or on its placed path (`arm` is "templates"). Otherwise a record when its name starts `ADR-<n>`
    ("canonical") or `spec-<n>` ("spec"), whatever its directory. Otherwise, never for a file named
    `README.md` (a catalog; `arm` is "readme"), it is a record by content when it carries a Status
    (ADR-074 Decision 1) and a one-line `## Context` or `## Decision` heading, and either a
    line-start `**Status:**` or is `kept` where records are ("content"). `status_value` is
    `record_status`'s; `kept` is whether its placed path is in a record directory. `root` is the
    repository root, which a caller walking a directory computes once."""
    path = Path(path)
    placed = record_placement(path, root)
    listed = (_listed_relative(path, root) if root is not None else None) or path
    status_value = record_status(text)[0]
    kept = _kept_where_records_are(list(placed.parent.parts), placed.name)
    spelled = [part for one in (_spelled_relatives(path, root) if root is not None else [path]) for part in one.parent.parts]
    if any(_TEMPLATES_DIRECTORY.fullmatch(part) for part in (*listed.parent.parts, *placed.parent.parts, *spelled)):
        return False, status_value, kept, "templates"
    if _NUMBERED_REF.match(path.name):
        return True, status_value, kept, "canonical"
    if _SPEC_NAME.match(path.name):
        return True, status_value, kept, "spec"
    if path.name.lower() == "readme.md":
        return False, status_value, kept, "readme"
    if status_value is None:
        return False, status_value, kept, None
    bold, heading = record_discriminators(text)
    # Outside a record directory a `**Status:**` and a `## Context` heading are also a product requirements
    # document's or a report's, so there the Status must be one adr-lint recognises (`status_kind`); kept
    # where records are, an unknown Status is still a record, undecided. An outside probe of a PHP monolith
    # (2026-10-07) read a PRD (`Implemented`) and a report (`⚠️ ACTION REQUIRED`) as records once the corpus
    # reader found content records anywhere (Decision 5); the owner chose to narrow the definition.
    recognised = heading and (kept or (bold and status_kind(status_value) is not None))
    return recognised, status_value, kept, "content" if recognised else None


def corpus_eligible(relative):
    """ADR-092 Decision 3: whether a corpus walk considers a path relative to the walked root.

    Its basename ends `.md` in any case, on every platform; it is not `README.md` in any case; and
    no directory between the root and the file is `tasks`, `templates` or a fixture tree
    (`UNINTERESTING_DIRECTORY`). Either separator splits it (CLAUDE.md §7)."""
    parts = [part for part in re.split(r"[\\/]", str(relative)) if part]
    if not parts:
        return False
    name = parts[-1].lower()
    if not name.endswith(".md") or name == "readme.md":
        return False
    return not any(part.lower() == "tasks" or _TEMPLATES_DIRECTORY.fullmatch(part)
                   or UNINTERESTING_DIRECTORY.fullmatch(part) for part in parts[:-1])


def under_uninteresting_directory(relative):
    """Whether a directory between a walked root and the file, `relative` to that root, is a fixture or
    generated tree (`UNINTERESTING_DIRECTORY`): no record of the repository lives there, and a negative
    golden fixture there is broken on purpose (a dangling link, a README that is a directory). Only the
    components below the root count, so a fixture corpus named as the root is still read.
    uninteresting.mjs's `relativePathIsUninteresting`, in Python. Either separator splits it (CLAUDE.md §7)."""
    parts = [part for part in re.split(r"[\\/]", str(relative)) if part]
    return any(UNINTERESTING_DIRECTORY.fullmatch(part) for part in parts[:-1])


# Memoised: adr-lint asks for one record's Status several times per run (main, check_adr, the done
# check), and each ask is a fence-aware walk of the whole text. On a 400,000-line record that cost
# 2.5s against 1.5s at v3.1.5 and ran the coverage job's 30s gate budget out (CI 677c63d).
@lru_cache(maxsize=16)
def record_status(text):
    """ADR-074 Decisions 1-2: `(value, source)` for a record's Status, or `(None, None)`.

    The value is what follows the first Status label or, when there is none, the first
    non-empty line of the `## Status` section (ADR-074 T2), with every `*`, `_` and
    backtick removed; `source` says where it was read (`inline` or `section`). A label
    inside a leading frontmatter block is read as YAML writes it, quotes and a trailing
    comment removed first (ADR-087 T1). A caller reading WHICH record a supersession
    names reads the raw line itself: removing `_` is right for classifying and wrong for
    a name (decision-corpus.mjs `rawStatus`)."""
    bullet = None
    for kind, value in _status_lines(text):
        if kind == "label":
            return value, "inline"
        if bullet is None:
            bullet = value
    if bullet is not None:
        return bullet, "inline"
    section = status_section(text)
    return (section, "section") if section is not None else (None, None)


def _status_lines(text):
    """`("label", value)` for each Status label line in document order, and `("bullet", value)` for the
    first `- Status:` bullet above the first heading, each with its markup removed. One walk serves both
    `record_status`, which takes the first label, and `status_labels`, which takes them all, so the two
    cannot disagree about which lines are labels. A generator: `record_status` stops at the first."""
    block = frontmatter_block(text)
    above, bullet_seen = True, False
    for index, line in unfenced_numbered([line for line, _start, _end in split_lines(text)], document=True):
        in_block = block is not None and block[0] < index < block[1]
        # Inside the frontmatter only a top-level key is the record's own: an indented line belongs to
        # a nested value, such as a `|` literal block quoting an example (the same review, finding 1).
        if in_block and line[:1] in (" ", "\t"):
            continue
        found = _STATUS_LINE.match(line)
        if found:
            value = found.group(1)
            if in_block:
                value = _frontmatter_value(value)
            yield "label", _STATUS_MARKUP.sub("", value).strip(_EDGE_SPACE)
            continue
        if above and _HEADING.match(line):
            above = False
        elif above and not bullet_seen:
            bullet = _STATUS_BULLET.match(line)
            if bullet:
                bullet_seen = True
                yield "bullet", _STATUS_MARKUP.sub("", bullet.group(1)).strip(_EDGE_SPACE)


@lru_cache(maxsize=16)
def status_labels(text):
    """Every Status label line's value, in order. BACKLOG §355: a record with two (Superseded, then
    Accepted) was read as the first by every reader, and nothing said a second one was there. Memoised,
    and a tuple, as `record_status` is: a 400,000-line record's walks once ran the coverage job's 30s out."""
    return tuple(value for kind, value in _status_lines(text) if kind == "label")


@lru_cache(maxsize=16)
def status_section(text):
    """The first readable line of a record's `## Status` section, markup removed; `""` when the
    section has none, and None when there is no such section. The section is found by `_sections`,
    the one fence-aware walk, so a `## Status` inside a code fence is text and a `### Status` is not
    the heading; a repeated heading yields the last, as `sections_of` does. The heading is matched
    case-insensitively, as lifecycle always matched it (ADR-074 T2).

    A readable line is non-empty, outside every fence inside the section (a fence's own marker
    lines included), and indented less than four columns, since an indented code block's line is
    an example (ADR-092 Decision 8). decision-corpus.mjs's `statusSection` is the same rule."""
    lines = None
    for heading, body, _start, _body_start, _end in _sections(text):
        if heading.lower() == "status":
            lines = body
    if lines is None:
        return None
    first = next((line.strip(_EDGE_SPACE) for _index, line in unfenced_numbered(lines)
                  if line.strip(_EDGE_SPACE) and indent_columns(line) < 4), "")
    return _STATUS_MARKUP.sub("", first).strip(_EDGE_SPACE)



# ADR-074 T4: a step that names `[proof: human: <reason>]`, and the step identity it hangs off.
_HUMAN_PROOF = re.compile(r"\[proof: human: (?P<reason>[^\]\r\n]*)\]")
# A step's own identity: `[S<n>]` under Proof map v1, or its number (`1.` or `1)`) in a corpus that
# gives none. Only a top-level item is a step: an indented numbered line is a sub-item of the step
# above it, not a new one (the /code-review of this batch).
_STEP_ID = re.compile(r"^(?:(?P<ordinal>\d+)[.)]|[-*])[ \t]+(?:\[S(?P<number>[1-9]\d*)\])?")


def unsigned_human_proof_steps(text):
    """ADR-074 T4: the Ordered Steps (`S<n>`) that name `[proof: human: …]` with a reason, when
    the task's Verification Log holds no `· human-observed ·` sign-off; [] otherwise.

    One reader for adr-lint's advice and adr-next's note, so when both speak they name the same
    steps. They do not always both speak: adr-lint advises on a task CLAIMED done, adr-next notes
    only a task its evidence makes done (a claimed-done task without evidence is READY there, with
    its own reason). It asks only whether a sign-off EXISTS: whether its note reads as a stop is
    adr-next's `human_outcome`, and `done` keeps its own rule — this is advice, never a refusal."""
    sections = sections_of(text)
    # ADR-120 T8: a sign-off covers the steps it names as whole words (`S2`, never `S20`); one naming none
    # covers every step, as before.
    signed = set()
    for line in sections.get("Verification Log", []):
        if "· human-observed ·" in line:
            named = re.findall(r"\bS[1-9]\d*\b", line)
            if not named:
                return []
            signed.update(named)
    steps, current = [], None
    for line in sections.get("Ordered Steps", []):
        step = _STEP_ID.match(line)
        # An item with an `[S<n>]` id is that step; a numbered item without one is `step <n>`
        # (corpora that write no ids went unadvised, the React SPA corpus at 559827d); a bullet without an id
        # is part of the step above it.
        if step and step.group("number"):
            current = f"S{step.group('number')}"
        elif step and step.group("ordinal"):
            current = f"step {step.group('ordinal')}"
        if (current and current not in steps and current not in signed
                and any(proof.group("reason").strip() for proof in _HUMAN_PROOF.finditer(line))):
            steps.append(current)
    return steps

def clipped(text, width):
    """`text` cut to `width` characters with `…` when it was longer, else whole.

    A quote a finding cuts must say it was cut, and one it did not cut must not say so: the
    gates sliced with `[:N]` and printed a cut quote as if whole, while two Verification Log
    sentences appended `…` to a row short enough to print whole (§355)."""
    # rstrip: a cut just after a space put the mark one space off the word ("abc …", the 3.8.13 probe).
    return text if len(text) <= width else text[:width].rstrip() + "…"

def status_word(value):
    """The run of Unicode letters and digits a Status value starts with, lower-cased, or None.
    The value is `record_status`'s, whose markup is already removed: removing it once is what
    lets a mutant that keeps it be seen (ADR-074 T1)."""
    run = _STATUS_RUN.match((value or "").strip(_EDGE_SPACE))
    return run.group(0).lower() if run else None


def status_kind(value):
    """ADR-074 Decision 3: `governing`, `pending`, `graveyard`, or None when undecided."""
    return _STATUS_KINDS.get(status_word(value))


# First-red test-body lock (ADR-050). One hasher, one parse, three callers.
# The calendar day is the day AFTER this repository's own 2026-09-12 evidence
# rows: a same-day cutover would refuse those rows, and F-1 forbids a later red
# from filling hashes the first red omitted.
TEST_HASH_REQUIRED_FROM = "2026-09-13"
TEST_LOCK_FIELD = (
    r"(?: · test-lock-sha256:(?P<test_lock>[0-9a-f]{64}))?"
    r"(?: · test-lock-b64:(?P<test_lock_b64>[A-Za-z0-9_-]+))?"
    r"(?: · test-lock-file:(?P<test_lock_file>[^\s·]+))?"
    r"(?: · test-lock-kind:(?P<test_lock_kind>relock|replace))?"
)
TEST_LOCK_FIELD_ANON = (
    r"(?: · test-lock-sha256:[0-9a-f]{64})?"
    r"(?: · test-lock-b64:[A-Za-z0-9_-]+)?"
    r"(?: · test-lock-file:[^\s·]+)?"
    r"(?: · test-lock-kind:(?:relock|replace))?"
)
_LOCK_SHA = re.compile(r"test-lock-sha256:([0-9a-f]{64})")
_LOCK_B64 = re.compile(r"test-lock-b64:([A-Za-z0-9_-]+)")
# ADR-129: a lock whose payload is a committed file, named repository-relative beside the row's sha.
_LOCK_FILE = re.compile(r" · test-lock-file:([^\s·]+)")
# The sha field of a tool-written row, in ONE place (ADR-088 T1). It was a literal copy in
# adr-lint, adr-verify, adr-next (twice) and here, and adr-next's copies still read 7 to 40 when the
# others read 4 to 64, so one task was `done` to adr-lint and `READY` to adr-next. git honours
# `core.abbrev` down to 4, and a SHA-256 repository prints up to 64 (BACKLOG §47). The pattern stays
# 4-64 for every format; `sha_fits` is what narrows it to the repository's object format.
SHA_FIELD = r"(?:[0-9a-f]{4,64}\*?|no-git)"
_MACHINE = re.compile(
    r"^- (?P<date>\d{4}-\d{2}-\d{2}) · " + SHA_FIELD + r" · "
    r"exit (?P<exit>\d+) · `"
)
_BDD_CALL_HEAD = re.compile(r"\b(?:it|test)\s*\(")
# adr-lint `_go_direct_test_definitions` plus go/testing isTest: Test + not-lowercase.
# `Fuzz` beside `Test`: a fuzz target is ordinary Go testing (`go test` runs its
# seed corpus) and rewriting its body is the same risk the lock exists for. A
# fuzz target is package-level and takes no receiver, so the method matcher
# and t.Run stay as they are. go-recall-service measured FuzzBeta invisible, 2026-09-13.
_GO_FUNC_TEST = re.compile(
    r"(?m)^[ \t]*func[ \t]+((?:Test|Fuzz)(?:[^a-z]\w*)?)[ \t]*\("
)
# spec-verify test_definition_exists: PHPUnit class method test* / Rust #[test] fn.
_PHP_FUNC_TEST = re.compile(r"\bfunction\s+&?\s*(test\w*)\s*\(", re.I)
_PHP_CLASS_OPEN = re.compile(r"\bclass\s+\w+[^;{]*\{")
_RUST_TEST_FN = re.compile(
    r"#\s*\[\s*(?:\w+::)*test(?:\s*\([^]]*\))?\s*\]"
    r"(?:\s*#\s*\[[^]]+\])*\s*(?:pub(?:\([^)]*\))?\s+)?"
    r"(?:async\s+)?fn\s+(\w+)\s*\(",
    re.S,
)
# spec-verify: PHP 8 #[Test] / PHPUnit\\Framework\\Attributes\\Test, then function.
_PHP_ATTR_TEST = re.compile(
    r"#\s*\[\s*(?:\\?PHPUnit\\Framework\\Attributes\\)?Test\s*\]"
    r"[^{;}]{0,300}\bfunction\s+&?\s*(\w+)\s*\(",
    re.S,
)
# PHPUnit 8.5 @test annotation lives in a comment; the masker blanks it.
_PHP_DOCBLOCK_TEST = re.compile(
    r"@test\b.*?\*/\s*(?:(?:public|protected|private|static|final|abstract)\s+)*"
    r"function\s+&?\s*(\w+)\s*\(",
    re.I | re.S,
)
# Same isTest name as package-level, with a receiver.
_GO_METHOD_TEST = re.compile(
    r"(?m)^[ \t]*func[ \t]+\([^)]+\)[ \t]+(Test(?:[^a-z]\w*)?)[ \t]*\("
)
# adr-lint test_body: t.Run("name",
_GO_T_RUN = re.compile(
    r"""\bt\.Run\s*\(\s*(['"`])([^'"`\n]+)\1\s*,""",
)
# spec-verify: function test_* or test_*() { at line start.
_SH_TEST_FN = re.compile(
    r"(?m)^[ \t]*(?:function[ \t]+(test\w*)(?:\s*\(\s*\))?|"
    r"(test\w*)\s*\(\s*\))\s*\{",
)
CONFIG_NAME = ".quality-harness.json"
# Swift Testing `@Test` (any arguments) / XCTest `func test*()` with no
# parameters. Matched on the masked text, so a commented-out or quoted
# declaration is not a test.
_SWIFT_TEST_ATTR = re.compile(
    r"@[ \t]*(?:`?Testing`?[ \t\r\n]*\.[ \t\r\n]*)?`?Test`?(?![\w`])")
_SWIFT_MODIFIER = re.compile(
    r"(?:public|package|internal|private|fileprivate|open|static|class|final|"
    r"nonisolated|override|mutating|dynamic|required)\b"
)
_SWIFT_XCTEST_FN = re.compile(
    r"(?<![\w`.])(?:(?:@\w+(?:\([^)\n]*\))?|public|package|internal|private|"
    r"fileprivate|open|final|nonisolated|override)\s+)*"
    r"func\s+(`?)(test\w*)\1\s*(\()\s*\)"
)
_SWIFT_LITERAL_OPEN = re.compile(r'(#*)("""|")')
_SWIFT_REGEX_OPEN = re.compile(r"(#+)/")


# --- GFM table rows ------------------------------------------------------------
# One reader for every gate that reads a Markdown table. It was adr-lint's alone, and the other readers kept their own
# `startswith("|")`, so a row GFM accepts without a leading pipe was read by one gate and dropped by the next
# (BACKLOG §381).
_UNESCAPED_PIPE = re.compile(r"(?<!\\)\|")
_DELIMITER_ROW = re.compile(r"^\|?(?:\s*:?-+:?\s*\|)+\s*:?-*:?\s*$")
# What begins another block, and so ends a table: a block quote, a list item, a thematic break, or an HTML block of a
# kind that can interrupt one (GFM HTML block types 1 to 6), as decision-corpus's BLOCK_START and HTML_BLOCK_START.
# An autolink or inline HTML is a row of the table (the Codex verification of c54110cb).
_BLOCK_START = re.compile(r"^(?:>|[-*+](?:\s|$)|\d{1,9}[.)](?:\s|$)|(?:\*\s*){3,}$|(?:-\s*){3,}$|(?:_\s*){3,}$)")
_HTML_BLOCK_START = re.compile(
    r"^<(?:(?:script|pre|style|textarea)(?:[ \t]|>|$)|!--|\?|![A-Za-z]|!\[CDATA\[|/?(?:address|article|aside|base|basefont|"
    r"blockquote|body|caption|center|col|colgroup|dd|details|dialog|dir|div|dl|dt|fieldset|figcaption|figure|footer|"
    r"form|frame|frameset|h[1-6]|head|header|hr|html|iframe|legend|li|link|main|menu|menuitem|nav|noframes|ol|optgroup|"
    r"option|p|param|section|source|summary|table|tbody|td|tfoot|th|thead|title|tr|track|ul)(?:[ \t]|/?>|$))", re.I | re.A)


def gfm_table_cells(line):
    r"""Cells of one GFM table row: the leading and trailing pipes optional, an escaped `\|` kept in its cell."""
    stripped = line.strip()
    cells = [cell.strip() for cell in _UNESCAPED_PIPE.split(stripped)]
    if stripped.startswith("|"):
        cells.pop(0)
    if len(cells) > 1 and stripped.endswith("|") and not stripped.endswith("\\|"):
        cells.pop()
    return cells


def gfm_table_scan(lines, column="change", readme=False):
    """The table rows of `lines` as GFM reads a table, as decision-corpus's `affectedFiles` reads one, each with the
    index of its table's header cell named `column` (Change by default), -1 under a header that names none, None
    outside a table.

    A table is a header, the delimiter under it with as many cells, and body rows to a blank line or another block.
    No row needs a leading pipe, and inside a table a line with no pipe is a one-cell row (GFM example 202). Outside
    one, a line with a pipe is kept, as every `|` line was. Requiring the leading pipe dropped a second `add` of one
    file from the collision check (the Codex review of the 3.8.40 plan), and a README `done` row from the evidence
    check (BACKLOG §381).

    `readme` reads a table as the README status check always has. A header and its delimiter open one wherever they
    sit, where GFM keeps them as rows inside a body: two status and wave tables written with no blank line between
    them are two tables to their author, and reading the second with the first's Status column advised on `T3, T5,
    T6` (BACKLOG §75). The delimiter's cell count need not be the header's, since a status word under a miscounted
    delimiter was still named before. And neither line is returned as a row, since a header naming a task id is not
    that task's status (the Codex review of b37e3815). Affected Files reads neither way: a body row could then
    redirect its Change column and drop a path.

    Each row is `(index, line, found, header)`: its place in `lines`, its line, the table's `column` index or None, and
    whether it is the header the table opened at (never true under `readme`, which returns neither header nor
    delimiter).
    """
    rows, found, delimiter = [], None, False
    for index, line in enumerate(lines):
        if delimiter:
            delimiter = False
            continue
        stripped = line.strip()
        if found is not None and (not stripped or _BLOCK_START.match(stripped) or _HTML_BLOCK_START.match(stripped)):
            found = None
        header_row = False
        if found is None or readme:
            if found is None and not _UNESCAPED_PIPE.search(stripped):
                continue
            header = gfm_table_cells(stripped)
            following = lines[index + 1].strip() if index + 1 < len(lines) else ""
            if _DELIMITER_ROW.match(following) and (readme or len(gfm_table_cells(following)) == len(header)):
                found = next((at for at, cell in enumerate(header) if cell.lower() == column), -1)
                header_row = True
                if readme:
                    delimiter = True
                    continue
        rows.append((index, line, found, header_row))
    return rows


def gfm_table_rows(lines, column="change", readme=False):
    """`gfm_table_scan` without the positions: each row's line and its table's `column` index."""
    return [(line, found) for _index, line, found, _header in gfm_table_scan(lines, column, readme)]


GfmRow = namedtuple("GfmRow", "index line cells found header delimiter")


def gfm_rows(lines):
    """The lines of a section that GFM reads as table rows, for a reader that must not lose a row written without its
    leading pipe (BACKLOG §381).

    A row has an unescaped pipe and sits inside a table, or leads with one as every row here did before. A line with a
    pipe and no leading pipe outside a table is prose: GFM renders no table without the delimiter row under a header,
    and a blocking check must not read a sentence as a row. A pipe-less line inside a table is a one-cell row to GFM
    and is not returned: no reader here has a use for one. `header` marks the row a table opened at, `delimiter` the
    line of dashes under it, `found` is as in `gfm_table_scan`.
    """
    rows = []
    for index, line, found, header in gfm_table_scan(lines):
        stripped = line.strip()
        if _UNESCAPED_PIPE.search(stripped) and (found is not None or stripped.startswith("|")):
            rows.append(GfmRow(index, line, gfm_table_cells(stripped), found, header,
                               bool(_DELIMITER_ROW.match(stripped))))
    return rows


def gfm_data_rows(lines):
    """The rows of a section's table that carry data: not the header the table opened at, nor the delimiter under it.

    A row as GFM reads one (`gfm_rows`), so a row written without its leading pipe is a row, and a header written
    without it is still the header (BACKLOG §381). Lines that open no table keep the older reading, where the first
    row is the header.
    """
    rows = gfm_rows(lines)
    data = [row for row in rows if not row.delimiter and not row.header]
    if not any(row.header for row in rows):
        data = data[1:]
    return data


def tests_table_rows(text):
    """(name, file) pairs from the Tests table, or an empty list."""
    rows = []
    for row in gfm_rows(sections_of(text).get("Tests", [])):
        cells = row.cells
        if len(cells) < 2 or cells[0].lower().startswith("test name"):
            continue
        if cells and set(cells[0]) <= set("-: "):
            continue
        def untick(cell):
            m = re.search(r"`([^`]+)`", cell)
            return (m.group(1) if m else cell).strip()
        name, rel = untick(cells[0]), untick(cells[1])
        if name and rel and name not in ("—", "-"):
            rows.append((name, rel.replace("\\", "/")))
    return rows


def vlog_has_test_lock(text, sha_format=None):
    """Whether any Verification Log machine row already carries a trailing lock.

    Rows whose sha does not fit `sha_format` are not read, as the lock reader does not read them:
    otherwise such a row stood in for a lock and no recovery lock was written (a review of 8fe4fa8)."""
    return any(_row_lock_sha(line)
               for line, _m in _vlog_machine_rows(
                   sections_of(text).get("Verification Log", []), sha_format))


def vlog_has_red(text, sha_format=None):
    """Whether any Verification Log machine row has a non-zero exit (rows whose sha fits)."""
    return any(m.group("exit") != "0"
               for _line, m in _vlog_machine_rows(
                   sections_of(text).get("Verification Log", []), sha_format))


def declared_check(root):
    """Trimmed `check` string, None when absent/ignored, or 'unproven'."""
    if root is None:
        return "unproven"
    path = Path(root) / CONFIG_NAME
    if not path.is_file():
        return None
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except OSError:
        return "unproven"
    except (json.JSONDecodeError, UnicodeError, TypeError, ValueError):
        return "unproven"
    if not isinstance(data, dict):
        return None
    check = data.get("check")
    if isinstance(check, str) and check.strip():
        return check.strip()
    return None


def _js_regex_span_end(text, i):
    """Index past a JS `/…/` we will keep, or None.

    `_swift_bare_regex_end` also matches division such as `8/"1/2"`. Trusting
    that candidate leaves a leftover quote that inverts stripper state (Codex
    high on 437f79d). Keep a candidate only when its interior has no quote, or
    the quote is the whole interior (`/"/`), an escape, or a character class.
    """
    end = _swift_bare_regex_end(text, i)
    if end is None or end - i < 3:
        return None
    inner = text[i + 1:end - 1]
    if not any(q in inner for q in '"\'`'):
        return end
    if inner in ('"', "'", "`", '\\"', "\\'", "\\`"):
        return end
    if inner.startswith("[") and "]" in inner:
        return end
    return None


def _quoted_span_end(text, i, python=False, go=False):
    """Index past the quoted literal at `text[i]`, or None if none opens there."""
    quote = text[i:i + 1]
    if quote not in "'\"`" or (python and quote == "`"):
        return None
    j, n = i + 1, len(text)
    while j < n:
        if text[j] == "\\" and j + 1 < n and not (go and quote == "`"):
            j += 2
            continue
        if text[j] == quote:
            return j + 1
        if text[j] == "\n" and quote != "`":
            return None
        j += 1
    return n


def _code_normalize(text, python=False, php=False, shell=False, rust=False,
                    go=False):
    """Whitespace-collapsed digest text with every literal kept byte-for-byte.

    The shared per-line collapse turned `"a  b"` into `"a b"`, so an assertion
    string could change without moving the hash. Same shape as `_swift_normalize`.
    """
    out, i, n, start = [], 0, len(text), 0

    def code(chunk):
        chunk = re.sub(r"[ \t]+", " ", chunk)
        return re.sub(r" ?\n[ \n]*", "\n", chunk)

    while i < n:
        if rust:
            prev_ok = i == 0 or not (text[i - 1].isalnum() or text[i - 1] == "_")
            raw = re.match(r'(?:b|c)?r(#*)"', text[i:]) if prev_ok else None
            if raw:
                hashes = raw.group(1)
                closer = '"' + hashes
                found = text.find(closer, i + raw.end())
                end = n if found < 0 else found + len(closer)
                out.append(code(text[start:i]))
                out.append(text[i:end])
                i = start = end
                continue
        heredoc = _heredoc_span(text, i, php=php, shell=shell)
        if heredoc is not None:
            head_end, payload_start, end = heredoc
            # The rest of the opener line is still code (`<<EOF | wc`).
            out.append(code(text[start:head_end]))
            out.append(code(text[head_end:payload_start]))
            out.append(text[payload_start:end])
            i = start = end
            continue
        if not (python or php or shell or rust or go):
            # JS `/…/` can hold a quote; treating that quote as a string
            # opener collapses the assertion (Codex on 6074117). Same
            # candidate rule as `_swift_bare_regex_end`.
            regex_end = _js_regex_span_end(text, i)
            if regex_end is not None:
                out.append(code(text[start:i]))
                out.append(text[i:regex_end])
                i = start = regex_end
                continue
        end = _quoted_span_end(text, i, python=python, go=go)
        if end is not None:
            out.append(code(text[start:i]))
            out.append(text[i:end])
            i = start = end
            continue
        i += 1
    out.append(code(text[start:]))
    return "".join(out).strip()

def body_digest(body, python=False, php=False, shell=False, rust=False,
                swift=False, go=False, hasher=1, ts=False, jsx=False):
    """SHA-256 of comment-stripped, whitespace-collapsed body; strings kept.

    `hasher=2` reads a JavaScript-family body with `_js_lex` (ADR-078 F-10): a
    template is kept whole, so a `//` inside a nested one is not a comment. Hasher 3
    reads it the same way with JSX when `jsx` (ADR-083). Every other language, and
    hasher 1, digest exactly as before.
    """
    text = body.replace("\r\n", "\n").replace("\r", "\n")
    if hasher >= 2 and not (python or php or shell or rust or swift or go):
        return hashlib.sha256(_h2_js_digest_text(text, ts, jsx).encode("utf-8")).hexdigest()
    if python:
        text = re.sub(r'"""(?:.|\n)*?"""', " ", text)
        text = re.sub(r"'''(?:.|\n)*?'''", " ", text)
    text = _strip_comments_keep_strings(
        text, python=python, php=php, shell=shell, rust=rust, swift=swift,
        go=go)
    if swift:
        return hashlib.sha256(_swift_normalize(text).encode("utf-8")).hexdigest()
    return hashlib.sha256(_code_normalize(
        text, python=python, php=php, shell=shell, rust=rust, go=go).encode("utf-8")).hexdigest()


def _char_is_escaped(text, i):
    """True when text[i] is preceded by an odd run of backslashes."""
    slashes = 0
    j = i - 1
    while j >= 0 and text[j] == "\\":
        slashes += 1
        j -= 1
    return slashes % 2 == 1

def _strip_comments_keep_strings(text, python=False, php=False, shell=False,
                                rust=False, swift=False, go=False):
    out, i, n, quote = [], 0, len(text), None
    pending = None
    while i < n:
        if pending is not None and i >= pending[0]:
            out.append(text[pending[0]:pending[1]])
            i, pending, quote = pending[1], None, None
            continue
        c = text[i]
        if quote:
            out.append(c)
            if c == "\\" and i + 1 < n and not (go and quote == "`"):
                out.append(text[i + 1])
                i += 2
                continue
            if c == quote:
                quote = None
            i += 1
            continue
        if swift:
            # A Swift literal is kept as ONE span: `"""` bodies, raw `#"…"#`
            # and interpolations with nested quotes would otherwise flip the
            # quote state and let a `//` inside the literal strip code. Only
            # the comments inside an interpolation's expression are stripped,
            # and a regex literal is kept verbatim for the same reason.
            literal = _swift_literal_scan(text, i)
            if literal is not None:
                end, interpolations = literal
                cursor = i
                for start, stop in interpolations:
                    out.append(text[cursor:start])
                    out.append(_strip_comments_keep_strings(text[start:stop], swift=True))
                    cursor = stop
                out.append(text[cursor:end])
                i = end
                continue
            end = _swift_regex_end(text, i)
            if end is not None:
                out.append(text[i:end])
                i = end
                continue
        if rust:
            prev_ok = i == 0 or not (text[i - 1].isalnum() or text[i - 1] == "_")
            raw = re.match(r'(?:b|c)?r(#*)"', text[i:]) if prev_ok else None
            if raw:
                hashes = raw.group(1)
                closer = '"' + hashes
                start = i + raw.end()
                found = text.find(closer, start)
                end = n if found < 0 else found + len(closer)
                out.append(text[i:end])
                i = end
                continue
        heredoc = _heredoc_span(text, i, php=php, shell=shell)
        if heredoc is not None:
            # The opener token is code and the rest of its line is stripped like
            # any other code; the payload, from the next line to the closer, is
            # data and is copied verbatim when the scan reaches it.
            out.append(text[i:heredoc[0]])
            pending = (heredoc[1], heredoc[2])
            i = heredoc[0]
            continue
        if not (python or php or shell or rust or swift or go):
            # Same JS `/…/` keep as `_code_normalize`: a quote inside `/"/`
            # must not start string state or `//` inside the next string is
            # stripped as a comment (Codex high on 6e0fe99).
            regex_end = _js_regex_span_end(text, i)
            if regex_end is not None:
                out.append(text[i:regex_end])
                i = regex_end
                continue
        if c in "'\"`" and not (python and c == "`"):
            quote = c
            out.append(c)
            i += 1
            continue
        if not python and not shell and c == "/" and i + 1 < n:
            nxt = text[i + 1]
            if nxt == "/":
                i += 2
                while i < n and text[i] != "\n":
                    i += 1
                continue
            if nxt == "*":
                if rust or swift:
                    depth, j = 1, i + 2
                    while j < n and depth:
                        if text.startswith("/*", j):
                            depth += 1
                            j += 2
                            continue
                        if text.startswith("*/", j):
                            depth -= 1
                            j += 2
                            continue
                        if text[j] == "\n":
                            out.append("\n")
                        j += 1
                    i = j
                    continue
                i += 2
                while i + 1 < n and not (text[i] == "*" and text[i + 1] == "/"):
                    if text[i] == "\n":
                        out.append("\n")
                    i += 1
                i = i + 2 if i + 1 < n else i + 1
                continue
        if python and c == "#":
            while i < n and text[i] != "\n":
                i += 1
            continue
        if php and c == "#" and not text.startswith("#[", i):
            while i < n and text[i] != "\n":
                i += 1
            continue
        if shell and c == "#" and (i == 0 or (text[i - 1] in " \t\n;|&" and not _char_is_escaped(text, i - 1))):
            while i < n and text[i] != "\n":
                i += 1
            continue
        out.append(c)
        i += 1
    return "".join(out)


@lru_cache(maxsize=8)
def _python_functions(text):
    """Index names and first body spans in AST walk order. Only the source determines the result."""
    try:
        tree = ast.parse(text)
    except (SyntaxError, ValueError):
        return (), {}
    offsets = [0]
    for line in text.splitlines(keepends=True):
        offsets.append(offsets[-1] + len(line))
    names, bodies = [], {}
    for node in ast.walk(tree):
        if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
            if node.name.startswith("test"):
                names.append(node.name)
            if node.name not in bodies and node.body:
                start = node.body[0].lineno - 1
                end = max(getattr(stmt, "end_lineno", stmt.lineno) for stmt in node.body)
                bodies[node.name] = (offsets[start], offsets[end])
    return tuple(names), bodies


def extract_test_names(text, python=False, go=False, php=False, rust=False,
                       shell=False, swift=False, hasher=1, ts=False, jsx=False):
    """Names this hasher can see in `text`."""
    if python:
        return list(_python_functions(text)[0])
    if go:
        names, seen = [], set()
        for name, _after in _iter_go_func_tests(text):
            if name not in seen:
                seen.add(name)
                names.append(name)
        for name, _after in _iter_go_method_tests(text):
            if name not in seen:
                seen.add(name)
                names.append(name)
        for name, _after in _iter_go_t_runs(text):
            if name not in seen:
                seen.add(name)
                names.append(name)
        return names
    if rust:
        return [name for name, _after in _iter_rust_fn_tests(text)]
    if swift:
        return [name for name, _after in _iter_swift_tests(text)]
    if shell:
        return [name for name, _after in _iter_sh_tests(text)]
    names, seen = [], set()
    if php:
        for name, _after in _iter_php_function_tests(text):
            if name not in seen:
                seen.add(name)
                names.append(name)
    for name in _iter_bdd_names(text, php=php, in_code=_h2_in_code(text, ts, jsx) if hasher >= 2 and not php else None):
        if name not in seen:
            seen.add(name)
            names.append(name)
    return names


def _matching_js_brace(text, start):
    """Index of the `}` matching `text[start] == '{'`, skipping strings/comments.

    Same class as arch-lint `scan_code_only`: raw `{`/`}` counting treats a
    brace inside a string as the closer and hashes a prefix. If the span cannot
    be established, return None — do not hash a prefix (ADR-005). Hash the
    ORIGINAL slice, not code_only (ADR-050).
    """
    if start >= len(text) or text[start] != "{":
        return None
    state = "code"
    escaped = False
    depth = 0
    index = start
    while index < len(text):
        char = text[index]
        pair = text[index:index + 2]
        if state == "code":
            if pair == "//":
                state = "line-comment"
                index += 2
                continue
            if pair == "/*":
                state = "block-comment"
                index += 2
                continue
            if char in ('"', "'"):
                state = char
                escaped = False
            elif char == "`":
                state = "raw-string"
            elif char == "{":
                depth += 1
            elif char == "}":
                depth -= 1
                if depth == 0:
                    return index
        elif state == "line-comment":
            if char == "\n":
                state = "code"
        elif state == "block-comment":
            if pair == "*/":
                state = "code"
                index += 2
                continue
        elif state == "raw-string":
            if char == "`":
                state = "code"
        else:
            if escaped:
                escaped = False
            elif char == "\\":
                escaped = True
            elif char == state:
                state = "code"
        index += 1
    return None

# Pure, so memoised like `_mask_lock_noncode`. A Go file is asked once per `func
# Test`/`t.Run` match, and the lock re-iterates those matches once per extracted
# name, so rescanning the prefix on every call was quadratic in the number of tests
# times the file size: 147 s of one adr-next run on a Windows Go corpus (BACKLOG §295
# item 23.1). One scan answers every position.
@lru_cache(maxsize=32)
def _js_like_code_positions(text):
    """bytes: 1 where `_js_like_in_code` answers True. One scan per text."""
    out = bytearray(len(text))
    state = "code"
    escaped = False
    index = 0
    while index < len(text):
        out[index] = state == "code"
        char = text[index]
        pair = text[index:index + 2]
        if state == "code":
            if pair == "//":
                state = "line-comment"
                index += 2
                continue
            if pair == "/*":
                state = "block-comment"
                index += 2
                continue
            if char in ("'", '"'):
                state = char
                escaped = False
            elif char == "`":
                state = "raw-string"
        elif state == "line-comment":
            if char == "\n":
                state = "code"
        elif state == "block-comment":
            if pair == "*/":
                state = "code"
                # The position between the two characters is past `*/` too: the
                # prefix scan answered "code" there, because its step of two
                # carried it past the asked position with the state already reset.
                out[index + 1] = 1
                index += 2
                continue
        elif state == "raw-string":
            if char == "`":
                state = "code"
        else:
            if escaped:
                escaped = False
            elif char == "\\":
                escaped = True
            elif char == state:
                state = "code"
        index += 1
    return bytes(out)


def _js_like_in_code(text, pos):
    """True when pos is in code, same machine as `_matching_js_brace`."""
    if pos < 0 or pos >= len(text):
        return False
    return _js_like_code_positions(text)[pos] == 1


def _iter_go_func_tests(text):
    """Package-level `func TestXxx` in code. Yields (name, after_open_paren)."""
    seen = set()
    for match in _GO_FUNC_TEST.finditer(text):
        func_at = text.find("func", match.start(), match.end())
        if func_at < 0 or not _js_like_in_code(text, func_at):
            continue
        name = match.group(1)
        if name in seen:
            continue
        seen.add(name)
        yield name, match.end()

def _iter_go_method_tests(text):
    """`func (recv) TestXxx` in code. Yields (name, after_open_paren)."""
    seen = set()
    for match in _GO_METHOD_TEST.finditer(text):
        func_at = text.find("func", match.start(), match.end())
        if func_at < 0 or not _js_like_in_code(text, func_at):
            continue
        name = match.group(1)
        if name in seen:
            continue
        seen.add(name)
        yield name, match.end()


def _iter_go_t_runs(text):
    """Quoted names in t.Run("name",. Yields (name, after the comma)."""
    seen = set()
    for match in _GO_T_RUN.finditer(text):
        if not _js_like_in_code(text, match.start()):
            continue
        name = match.group(2)
        if name in seen:
            continue
        seen.add(name)
        yield name, match.end()


# No arithmetic guard here: `_in_arithmetic` refuses every `<<` inside `((…))`
# before this regex is consulted. A lookahead on what follows the marker was
# tried first and was stepped around by backtracking (`true` → `tru`), then
# made unreachable by that refusal — a guard nothing can fail is not kept.
_PHP_HEREDOC_OPEN = re.compile(r"<<<[ \t]*(['\"]?)([A-Za-z_]\w*)\1[^\n]*\n")
_SH_HEREDOC_OPEN = re.compile(r"<<-?[ \t]*(['\"]?)([A-Za-z_]\w*)\1[^\n]*\n")


def _heredoc_span(text, i, php=False, shell=False):
    """(head_end, payload_start, end) of the heredoc opening at `text[i]`, or None.

    PHP `<<<MARKER` closes at `MARKER;?` alone on a line; shell `<<[-]MARKER`
    at `MARKER`. `head_end` is just past the marker, `payload_start` the line
    after the opener, `end` past the closer line. Shared by the masker, which
    blanks the whole span, and the digest stripper, which keeps the PAYLOAD
    verbatim while the rest of the opener line is still code — so a `# comment`
    after `<<EOF` stays a comment, and a `//` URL or a `#` line INSIDE the
    heredoc is data. Not a heredoc: `<<<word` (a here-string; its second `<`
    must not open one) and a `<<` inside `((…))`, which is a shift whatever
    follows its right operand (`$((1 << true))`, `$((1 << true + 0))`). An
    unterminated heredoc runs to the end.
    """
    if php and text.startswith("<<<", i):
        opener, closer = _PHP_HEREDOC_OPEN, ";?"
    elif (shell and text.startswith("<<", i) and (i == 0 or text[i - 1] != "<")
          and not _in_arithmetic(text, i)):
        opener, closer = _SH_HEREDOC_OPEN, ""
    else:
        return None
    start = opener.match(text, i)
    if not start:
        return None
    tail = start.end()
    close = re.search(
        rf"(?m)^[ \t]*{re.escape(start.group(2))}{closer}[ \t]*(?:\n|$)", text[tail:])
    end = len(text) if close is None else tail + close.end()
    return start.end(2) + len(start.group(1)), tail, end


_ARITHMETIC_BETWEEN = re.compile(r"[\w\s+\-*/%&|^~!<>=?:,$#]*")


def _in_arithmetic(text, i):
    """True only when `text[i]` is unmistakably a shift inside a same-line `((…))`.

    The two errors are not symmetric. Calling a real heredoc a shift leaves its
    payload unmasked, a `}` in it closes the function early, and the lock holds a
    PROVEN hash of a prefix (Codex, 2026-09-13: `$(( $(if …; then cat <<EOF` and a
    multi-line string carrying `((`). Calling a shift a heredoc costs UNPROVEN or
    a comment that moves the digest. So the text between the last `((` on this
    line and the `<<` must be purely arithmetic: no quote, no paren, no `;`, no
    `{`. `$(( (a+b) << c ))` is refused and reads as a heredoc — fail-closed.
    """
    line_start = text.rfind("\n", 0, i) + 1
    opened = text.rfind("((", line_start, i)
    if opened < 0:
        return False
    between = text[opened + 2:i]
    if "))" in between:
        return False
    return _ARITHMETIC_BETWEEN.fullmatch(between) is not None


# A Rust char literal: one char, or an escape (`'\n'`, `'\''`, `'\x41'`, `'\u{1F600}'`), then
# the closing quote. Anything else after a `'` is a lifetime or a label, which is code. The
# `\xNN` arm is listed before the one-char escape: without it `'\x41'` was no literal, its
# closing quote opened `','`, and a `'"'` beside it swallowed the file (Codex, c7da73b). A
# unicode escape is one to six hex digits each followed by any number of `_` — the Reference's
# grammar, not "up to six of digits-or-underscore": `'\u{0_0_0_0_4_1}'` is valid Rust and was
# no literal to the shorter form (Codex, 153b762).
_RUST_CHAR_LITERAL = re.compile(r"'(?:[^'\\\n]|\\(?:x[0-9a-fA-F]{2}|u\{(?:[0-9a-fA-F]_*){1,6}\}|[^xu\n]))'")


# JavaScript reads `/` as a regex literal or a division from the previous
# significant token. The rule lived in spec-verify, which imports it back from
# here, so the test-lock masker and spec-verify's definition check read one
# rule (BACKLOG §212). adr-lint carries a third copy that differs; that is
# §212's named sibling, not reconciled here.
REGEX_MAY_FOLLOW = set("(,=:[!&|?{};+-*~^%")
REGEX_MAY_FOLLOW_WORD = {"return", "typeof", "case", "in", "of", "delete", "void", "instanceof",
                         "do", "else", "yield", "await"}


CONTROL_HEADER = {"if", "while", "for", "with"}


def starts_regex(text, i):
    """Whether the `/` at `i` opens a regex literal rather than dividing.

    JavaScript decides this from the previous significant token: after a VALUE it
    is division, after an operator or an opening bracket it is a regex.

    Getting it wrong in the DIVISION direction is the expensive one, which the
    first version of this function had backwards. A `/` misread as division
    leaves a real regex unmasked, and an apostrophe inside it — `/it's/` — then
    opens a string that runs on until the next apostrophe ANYWHERE in the file.
    A `/` misread as a regex only blanks to the end of one line. The quote
    scanner is line-bounded for the same reason, so neither mistake can reach
    past the line any more; this function still tries to be right.
    """
    j = i - 1
    while j >= 0 and text[j] in " \t\r\n":
        j -= 1
    if j < 0:
        return True
    # A POSTFIX `++`/`--` ends a value, so the `/` after it divides. Read as the
    # operator `+`, `n++ / 2; if (x) { /re/ }` masked from the division through
    # the next regex, a `{` included, and the test-lock hashed a body that ended
    # before its assertion — found by the Codex review of the §212 fix.
    if text[j] in "+-" and j > 0 and text[j - 1] == text[j]:
        return False
    if text[j] in REGEX_MAY_FOLLOW:
        return True
    # `)` is the ambiguous one. Closing a CALL or a grouping it is a value, so
    # `/` divides; closing an `if`/`while`/`for` header it is not, and a regex
    # may follow — `if (ready) /it's/.test(v)` is valid JavaScript. Found
    # 2026-08-28 by an independent review, in the fix for this same defect one
    # shape over. Walk back to the matching `(` and read the word before it.
    if text[j] == ")":
        depth, k = 0, j
        while k >= 0:
            if text[k] == ")":
                depth += 1
            elif text[k] == "(":
                depth -= 1
                if depth == 0:
                    break
            k -= 1
        if k < 0:
            return False
        k -= 1
        while k >= 0 and text[k] in " \t\r\n":
            k -= 1
        end = k
        while k >= 0 and (text[k].isalnum() or text[k] == "_"):
            k -= 1
        return text[k + 1:end + 1] in CONTROL_HEADER
    k = j
    while k >= 0 and (text[k].isalnum() or text[k] == "_"):
        k -= 1
    return text[k + 1:j + 1] in REGEX_MAY_FOLLOW_WORD


def js_regex_end(text, i):
    """End of the regex literal opening at `i`, or None when it was a division.

    A regex cannot span a line, and `/` inside a character class is literal. If
    no closing `/` is found on the line it was division after all.
    """
    end, in_class, n = i + 1, False, len(text)
    while end < n and text[end] != "\n":
        char = text[end]
        if char == "\\":
            end += 2
            continue
        if char == "[":
            in_class = True
        elif char == "]":
            in_class = False
        elif char == "/" and not in_class:
            return end + 1
        end += 1
    return None


# Hasher 2's JavaScript lexer (ADR-078). Every reader above is hasher 1 and stays
# byte-identical, because the locks recorded before it were taken with it (F-1).
_H2_JUMP_WORDS = {"break", "continue"}
# Reserved words. After one that cannot end a value a `/` opens a regex: `debugger`
# and `return` end a statement or begin an expression, never a value (Codex review of
# 01443dd). `this`, `super`, `null`, `true` and `false` are values.
_H2_RESERVED = {
    "break", "case", "catch", "class", "const", "continue", "debugger", "default",
    "delete", "do", "else", "enum", "export", "extends", "finally", "for", "function",
    "if", "import", "in", "instanceof", "new", "return", "switch", "throw", "try",
    "typeof", "var", "void", "while", "with",
}
_H2_VALUE_WORDS = {"this", "super", "null", "true", "false"}
# Contextual keywords that can precede a regex as a keyword (`for (x of /a/)`,
# `yield /a/`, `await /a/`) and a division as an identifier (`of / 2`). Which one
# needs a parser, so a `/` after one is not placed (F-7).
_H2_CONTEXTUAL = {"of", "yield", "await"}
# JavaScript's line terminators and its white space beyond ASCII (ECMA-262 §12.2-3).
_H2_LINE_END = "\n\r  "


def _h2_space(c):
    """Whether `c` is JavaScript white space or a line terminator."""
    return c in " \t\n\r\v\f ﻿  " or (
        ord(c) > 127 and unicodedata.category(c) == "Zs")


def _h2_line_end(text, i):
    """Index of the first line terminator at or after `i`, or len(text)."""
    ends = [k for k in (text.find(c, i) for c in _H2_LINE_END) if k >= 0]
    return min(ends) if ends else len(text)


def _h2_regex_end(text, i):
    """End of the regex literal opening at `i`, or None when it never closes.

    `js_regex_end`, with every JavaScript line terminator ending the search.
    """
    end, in_class, n = i + 1, False, len(text)
    while end < n and text[end] not in _H2_LINE_END:
        char = text[end]
        if char == "\\":
            end += 2
            continue
        if char == "[":
            in_class = True
        elif char == "]":
            in_class = False
        elif char == "/" and not in_class:
            return end + 1
        end += 1
    return None


def _h2_is_value(prev):
    """Whether the token `prev` ends a value, so a `++`/`--` after it is postfix."""
    kind = prev[0]
    if kind == "value":
        return True
    if kind == "word":
        word, dot = prev[1], prev[2]
        return dot or word in _H2_VALUE_WORDS or word not in _H2_RESERVED | _H2_CONTEXTUAL
    return kind == "close_paren" and prev[1] not in CONTROL_HEADER


def _h2_slash_opens_regex(prev, ts):
    """True for a regex, False for a division, None when the context cannot say (F-5).

    After `}` the brace may close a block (regex) or an object literal (division),
    after a lone `>` in TypeScript it may close a type argument (`f<number> / 3`),
    and after `of`, `yield` or `await` the word may be a keyword or a name. Telling
    any of these apart needs a parser, so none is guessed (F-7). A word after `.` —
    across comments too — is a property name, and a word after `break`/`continue` is
    a label, after which a new statement may open a regex.
    """
    kind = prev[0]
    if kind == "start":
        return True
    if kind == "value":
        return False
    if kind == "word":
        word, dot, label = prev[1], prev[2], prev[3]
        if dot:
            return False
        if label:
            return True
        if word in _H2_CONTEXTUAL:
            return None
        return word in _H2_RESERVED and word not in _H2_VALUE_WORDS
    if kind == "close_paren":
        return prev[1] in CONTROL_HEADER
    if kind == "close_brace":
        return None
    if prev[1] == ">" and ts:
        return None
    return True


@lru_cache(maxsize=32)
def _js_lex(text, ts=False, jsx=False):
    """(masked, kinds, stop, templates) for a JavaScript-family text, read as JavaScript reads it.

    `kinds` marks each position code (0), literal — string, template text or
    regex — (1), comment (2), or unknown (3). `masked` keeps code and newlines,
    turns a comment or anything unknown into spaces, and a literal into NUL, so a
    brace matcher sees only code (a template's `${…}` is code, its text and
    delimiters are not, F-6) and a literal is never mistaken for the white space
    before an arrow's expression body (Codex review of 01443dd). `stop` is the first
    position whose literal, comment or `/` could not be established, and everything
    from it is unknown (F-7): nothing after it is named and no body reaching it is
    bounded — UNPROVEN, never a guess or a prefix. `templates` holds each outermost
    template's span, which the digest keeps whole (F-10).

    With `jsx` (ADR-083), a `<` where a regex could start, followed by a name or `>`,
    opens a JSX element: tag and attribute names, attribute strings and text are
    literal, and an expression's `{…}` is code whose braces are literal, as a
    template's `${…}` is. An element it cannot read is a stop (F-7). Left False, it
    reads every file as ADR-078's hasher 2 does (F-2).
    """
    n = len(text)
    kinds = bytearray(n)
    stop = None
    # Open contexts, innermost last: ["tpl", depth] for a template's `${…}`, depth
    # counting braces inside it; ["jsx", depth, mode, back, name] for a JSX element,
    # whose mode is "tag", "children", or "expr" inside one of its `{…}` (depth
    # counting braces there), `back` being the mode that expression returns to.
    # Without `jsx` only template frames are pushed, so the reading is hasher 2's.
    ctx = []
    parens = []      # for each open `(`, the word before it
    templates = []
    regexes = []     # a regex literal right after `=>`: its `/` stays in `masked`
    outer = None
    outer_jsx = None  # where the outermost open element began
    prev = ("start",)
    i = 0

    def mark(start, end, kind):
        for j in range(start, end):
            kinds[j] = kind

    def template_text(j):
        """End of the template text from `j`, and whether it opened a `${`."""
        while j < n:
            c = text[j]
            if c == "\\":
                j += 2
                continue
            if c == "`":
                return j + 1, False
            if c == "$" and j + 1 < n and text[j + 1] == "{":
                return j + 2, True
            j += 1
        return None, False

    def jsx_name(j):
        """End of a JSX tag or attribute name starting at `j`; `j` when none starts there."""
        if j < n and (text[j].isalpha() or text[j] in "_$"):
            j += 1
            while j < n and (text[j].isalnum() or text[j] in "_$.:-"):
                j += 1
        return j

    def opens_element(j):
        """Where the `<` at `j` opening an element ends its name (`j + 1` for `<>`), or None."""
        if j + 1 < n and text[j + 1] == ">":
            return j + 1
        end = jsx_name(j + 1)
        if end == j + 1:
            return None
        if ts:
            k = end
            if text[j + 1:end] == "const":
                # `<const T,>`: a const type parameter, not an element named `const` (F-3).
                while k < n and _h2_space(text[k]):
                    k += 1
                if jsx_name(k) > k:
                    return None
            while k < n and _h2_space(text[k]):
                k += 1
            # `<T,>`, `<T = U>` and `<T extends U>` before an arrow are type parameters (F-3).
            word_after = k + 7 < n and (text[k + 7].isalnum() or text[k + 7] in "_$")
            if text.startswith((",", "="), k) or (text.startswith("extends", k) and not word_after):
                return None
        return end

    def push_element(j, end):
        """Open the element whose `<` is at `j` and whose name ends at `end`; the next position."""
        nonlocal outer_jsx
        if not any(frame[0] == "jsx" for frame in ctx):
            outer_jsx = j
        if end == j + 1:   # `<>`, a fragment
            mark(j, j + 2, 1)
            ctx.append(["jsx", 0, "children", "children", ""])
            return j + 2
        mark(j, end, 1)
        ctx.append(["jsx", 0, "tag", "tag", text[j + 1:end]])
        if ts and end < n and text[end] == "<":
            # `<Table<Row> …>`: a generic component's type arguments, balanced, are literal.
            depth, k = 0, end
            while k < n:
                if text.startswith("=>", k):
                    k += 2
                    continue
                depth += {"<": 1, ">": -1}.get(text[k], 0)
                if depth == 0:
                    mark(end, k + 1, 1)
                    return k + 1
                k += 1
        return end

    def element_closed():
        """Code resumes after a value, unless the element's parent is still reading children."""
        nonlocal prev, outer_jsx
        if not any(frame[0] == "jsx" for frame in ctx):
            outer_jsx = None
        if not (ctx and ctx[-1][0] == "jsx" and ctx[-1][2] != "expr"):
            prev = ("value",)

    def jsx_step(j):
        """Read one piece of the open element at `j`: the next position, or None for a stop."""
        nonlocal prev
        frame = ctx[-1]
        c = text[j]
        if c == "{":
            mark(j, j + 1, 1)
            frame[1], frame[3], frame[2] = 0, frame[2], "expr"
            prev = ("start",)
            return j + 1
        if frame[2] == "tag":
            if _h2_space(c) or c == "=":
                mark(j, j + 1, 1)
                return j + 1
            if text.startswith("/>", j) or c == ">":
                end = j + (2 if c == "/" else 1)
                mark(j, end, 1)
                if c == "/":
                    ctx.pop()
                    element_closed()
                else:
                    frame[2] = "children"
                return end
            if text.startswith("//", j):
                end = _h2_line_end(text, j)
                mark(j, end, 2)
                return end
            if text.startswith("/*", j):
                end = text.find("*/", j + 2)
                if end < 0:
                    return None
                mark(j, end + 2, 2)
                return end + 2
            if c in "'\"":
                end = text.find(c, j + 1)
                if end < 0:
                    return None
                mark(j, end + 1, 1)
                return end + 1
            end = jsx_name(j)
            if end == j:
                return None
            mark(j, end, 1)
            return end
        if text.startswith("</", j):
            k = j + 2
            while k < n and _h2_space(text[k]):
                k += 1
            end = jsx_name(k)
            name = text[k:end]
            while end < n and _h2_space(text[end]):
                end += 1
            if end >= n or text[end] != ">" or name != frame[4]:
                return None
            mark(j, end + 1, 1)
            ctx.pop()
            element_closed()
            return end + 1
        if c == "<":
            end = opens_element(j)
            return None if end is None else push_element(j, end)
        end = j
        while end < n and text[end] not in "{<":
            end += 1
        mark(j, end, 1)
        return end

    if text.startswith("#!"):
        end = _h2_line_end(text, 0)
        mark(0, end, 2)
        i = end
    while i < n:
        if ctx and ctx[-1][0] == "jsx" and ctx[-1][2] != "expr":
            after = jsx_step(i)
            if after is None:
                stop = i
                break
            i = after
            continue
        c = text[i]
        if _h2_space(c):
            i += 1
            continue
        if text.startswith("//", i):
            end = _h2_line_end(text, i)
            mark(i, end, 2)
            i = end
            continue
        if text.startswith("/*", i):
            end = text.find("*/", i + 2)
            if end < 0:
                stop = i
                break
            mark(i, end + 2, 2)
            i = end + 2
            continue
        if c in "'\"":
            j = i + 1
            while j < n and text[j] != c and text[j] not in "\n\r":
                j += 2 if text[j] == "\\" else 1
            if j >= n or text[j] != c:
                stop = i
                break
            mark(i, j + 1, 1)
            prev = ("value",)
            i = j + 1
            continue
        if c == "}" and ctx and ctx[-1][0] == "jsx" and ctx[-1][1] == 0:
            # The `}` closing a JSX expression: the element reads on (F-1).
            mark(i, i + 1, 1)
            ctx[-1][2] = ctx[-1][3]
            i += 1
            continue
        if c == "`" or (c == "}" and ctx and ctx[-1][0] == "tpl" and ctx[-1][1] == 0):
            if c == "`" and not any(frame[0] == "tpl" for frame in ctx):
                outer = i
            if c == "}":
                ctx.pop()
            end, opened = template_text(i + 1)
            if end is None:
                stop = outer if outer is not None else i
                break
            mark(i, end, 1)
            if opened:
                ctx.append(["tpl", 0])
                prev = ("start",)
            else:
                prev = ("value",)
                if not any(frame[0] == "tpl" for frame in ctx):
                    templates.append((outer, end))
                    outer = None
            i = end
            continue
        if c == "/":
            regex = _h2_slash_opens_regex(prev, ts)
            if regex is None:
                stop = i
                break
            if regex:
                end = _h2_regex_end(text, i)
                if end is None:
                    stop = i
                    break
                while end < n and (text[end].isalnum() or text[end] in "_$"):
                    end += 1
                mark(i, end, 1)
                if prev == ("op", "=>"):
                    regexes.append(i)
                prev = ("value",)
                i = end
                continue
            prev = ("op", "/")
            i += 1
            continue
        # A `<` after a `<` is a shift (`1<<bits`), never an element (the stand-in review of ADR-083).
        if jsx and c == "<" and prev != ("op", "<") and _h2_slash_opens_regex(prev, ts) is True:
            end = opens_element(i)
            if end is not None:
                i = push_element(i, end)
                continue
        if c.isalnum() or c in "_$#\\" or ord(c) > 127:
            j = i
            while j < n and (text[j].isalnum() or text[j] in "_$#\\"
                             or (ord(text[j]) > 127 and not _h2_space(text[j]))):
                j += 1
            if c.isdigit():
                prev = ("value",)
            else:
                dot = prev == ("op", ".")
                label = prev[0] == "word" and not prev[2] and prev[1] in _H2_JUMP_WORDS
                before = prev[1] if prev[0] == "word" and not prev[2] else None
                prev = ("word", text[i:j], dot, label, before)
            i = j
            continue
        if c == "(":
            header = prev[1] if prev[0] == "word" and not prev[2] else None
            if header == "await" and prev[4] == "for":
                header = "for"   # `for await (…)` is a for header (Codex review of 01443dd)
            parens.append(header)
            prev = ("op", "(")
        elif c == ")":
            prev = ("close_paren", parens.pop() if parens else None)
        elif c == "]":
            prev = ("value",)
        elif c == "{":
            if ctx:
                ctx[-1][1] += 1
            prev = ("op", "{")
        elif c == "}":
            if ctx:
                ctx[-1][1] -= 1
            prev = ("close_brace",)
        elif text.startswith("=>", i):
            prev = ("op", "=>")
            i += 2
            continue
        elif text.startswith("++", i) or text.startswith("--", i):
            prev = ("value",) if _h2_is_value(prev) else ("op", c)
            i += 2
            continue
        elif c == "!" and ts and _h2_is_value(prev) and not text.startswith("!=", i):
            prev = ("value",)   # TypeScript's non-null assertion ends a value: `n! / 2`
        else:
            prev = ("op", c)
        i += 1
    if stop is None and ctx:
        # The file ended inside a `${…}` or an element: it never closed (F-7).
        stop = min(start for start in (outer, outer_jsx) if start is not None)
    if stop is not None:
        mark(stop, n, 3)
    masked = "".join(
        ch if kinds[j] == 0 or ch == "\n" else "\0" if kinds[j] == 1 else " "
        for j, ch in enumerate(text))
    # A regex literal that OPENS an arrow's expression body leaves its `/` in the
    # masked view, so `bdd_callback_body` still refuses that body, as under hasher 1
    # — held by the locked `a regex literal that closes the call is UNPROVEN, not a
    # truncated hash`. A regex anywhere else is masked, as hasher 1's masker blanked
    # it (`a quote or a paren inside a JS regex literal does not cost a test its
    # locked body`), and a block body is bounded by braces, which a `/` does not touch.
    if regexes:
        masked = list(masked)
        for j in regexes:
            masked[j] = "/"
        masked = "".join(masked)
    return masked, bytes(kinds), stop, tuple(templates)


def _h2_in_code(text, ts=False, jsx=False):
    """A predicate: is position `p` of `text` code to hasher 2, or with `jsx` hasher 3 (F-4)."""
    kinds = _js_lex(text, ts, jsx)[1]
    return lambda p: 0 <= p < len(kinds) and kinds[p] == 0



# ADR-079: the suffixes every gate's JavaScript arm reads with `_js_lex` — one set, so no
# reader keeps a list that leaves `.mts` or `.cts` to a different reading.
JS_FAMILY_SUFFIXES = (".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx", ".mts", ".cts")
_JS_TS_SUFFIXES = (".ts", ".tsx", ".mts", ".cts")
# The suffixes that may hold JSX, read with it (ADR-083 F-3). Plain TypeScript cannot.
JSX_SUFFIXES = (".js", ".mjs", ".cjs", ".jsx", ".tsx")


def js_reading(text, suffix):
    """`(masked, kinds, complete)` of a JavaScript-family text, read as the lock reads it.

    ADR-079. `complete` is False when the lexer stopped before the end of the file: a name
    it did not find may lie past the stop, so such a name is UNPROVEN, never missing.
    """
    suffix = suffix.lower()
    masked, kinds, stop, _ = _js_lex(text, suffix in _JS_TS_SUFFIXES, suffix in JSX_SUFFIXES)
    return masked, kinds, stop is None


# adr-lint's registration vocabulary, kept as it was (ADR-079 Residuals): receivers,
# modifiers (`test.skip`, `it.only`) and `describe` count, as its title, body and
# enforcement readers counted them before they shared this one.
_JS_LOOKUP_HEAD = re.compile(
    r"\b(?:(?:it|test|describe|context|specify|scenario)(?:\.\w+)*|t\.Run)\s*\(")


def js_test_lookup(text, name, suffix):
    """`(status, after_comma, masked)` for the call that registers `name` (ADR-079).

    `found` when a call head at a code offset carries that title, decoded as the lock
    decodes it; then `after_comma` is where its callback starts. `missing` when none does
    in a file the lexer read to its end, and `unproven` when none does in a file it did not.
    """
    masked, kinds, complete = js_reading(text, suffix)
    n = len(text)
    for head in _JS_LOOKUP_HEAD.finditer(text):
        if kinds[head.start()] != 0:
            continue
        i = head.end()
        while i < n and (text[i] in " \t\n\r" or kinds[i] == 2):   # a comment the lexer placed
            i += 1
        parsed = _parse_bdd_string(text, i)
        if parsed is None or parsed[2] or parsed[0] != name:
            continue
        j = parsed[1]
        while j < n and (text[j] in " \t\n\r" or kinds[j] == 2):
            j += 1
        if j < n and text[j] == ",":
            return "found", j + 1, masked
    return ("missing" if complete else "unproven"), None, masked


def _h2_js_digest_text(text, ts=False, jsx=False):
    """Hasher 2's digest text: comments out, code collapsed, every literal kept.

    The same normalisation hasher 1 applies, from the lexer's spans, so a body
    both read alike digests alike, and a template is kept whole (F-10).
    """
    _masked, kinds, _stop, templates = _js_lex(text, ts, jsx)
    verbatim = bytearray(len(text))
    for start, end in templates:
        for j in range(start, end):
            verbatim[j] = 1
    out, buf, i, n = [], [], 0, len(text)

    def flush():
        chunk = re.sub(r"[ \t]+", " ", "".join(buf))
        out.append(re.sub(r" ?\n[ \n]*", "\n", chunk))
        buf.clear()

    while i < n:
        keep = verbatim[i] or kinds[i] in (1, 3)
        j = i
        while j < n and (verbatim[j] or kinds[j] in (1, 3)) == keep and (keep or kinds[j] == kinds[i]):
            j += 1
        chunk = text[i:j]
        if keep:
            flush()
            out.append(chunk)
        elif kinds[i] == 2:
            buf.append("\n" * chunk.count("\n"))
        else:
            buf.append(chunk)
        i = j
    flush()
    return "".join(out).strip()


# Pure, so memoised: the lock hashes every named test of a file by masking that
# file, and one record's tests can name hundreds in one large test file. Unshared,
# that was 226 JS-aware masks of one 137 KB file — about 17 s, enough to have
# adr-lint killed in CI on three records (1827ac0). The result is a str, so a
# cached one cannot be mutated by a caller.
@lru_cache(maxsize=32)
def _mask_lock_noncode(text, hash_comments=False, heredocs=False, rust_raw=False,
                       shell_heredocs=False, swift=False, go=False, js=False):
    """Blank comments/strings/heredocs; keep offsets. spec-verify mask_noncode subset.

    spec-verify imports this module, so the masker cannot be imported from there.
    PHP needs hash comments and heredocs; Rust uses C-like comments and quotes.
    rust_raw blanks r#"..."# and nested /* */; shell_heredocs blanks << after PHP <<<.
    swift blanks every Swift literal WHOLE (quotes included, so the brace matcher
    sees no quote to re-open), `#/…/#` regex literals and nested /* */, and keeps
    backtick identifiers as code. A bare `/…/` regex literal is not masked; a body
    that might hold one is refused by `_swift_ambiguous_slash`.
    go treats backtick strings as raw (backslash is content). Interpreted quotes still C-escape.
    """
    out = list(text)
    # What the JS operand rule reads: `out` with every masked regex literal ending
    # in a value character. A blanked literal left the token BEFORE it as the
    # previous one, so `/x/ / 2` read `=` and the division opened a regex that
    # swallowed the next `{` (Codex review, round 3).
    view = list(text) if js else None
    i, n = 0, len(text)

    def blank(start, end, keep_quotes=False):
        for j in range(start, end):
            if out[j] != "\n" and not (keep_quotes and j in (start, end - 1)):
                out[j] = " "
                if view is not None:
                    view[j] = " "

    while i < n:
        if swift:
            literal = _swift_literal_scan(text, i)
            end = literal[0] if literal is not None else _swift_regex_end(text, i)
            if end is not None:
                blank(i, end)
                i = end
                continue
            if text[i] == "`":
                # An escaped identifier (`default`) is code: kept, so a test
                # declared with one has a name, and not read as a JS template.
                close = text.find("`", i + 1)
                if close != -1 and "\n" not in text[i:close]:
                    i = close + 1
                    continue
        if rust_raw:
            prev_ok = i == 0 or not (text[i - 1].isalnum() or text[i - 1] == "_")
            raw = re.match(r'(?:b|c)?r(#*)"', text[i:]) if prev_ok else None
            if raw:
                hashes = raw.group(1)
                closer = '"' + hashes
                start = i + raw.end()
                found = text.find(closer, start)
                end = n if found < 0 else found + len(closer)
                blank(i, end)
                i = end
                continue
        heredoc = _heredoc_span(text, i, php=heredocs, shell=shell_heredocs)
        if heredoc is not None:
            blank(i, heredoc[2])
            i = heredoc[2]
        elif text.startswith("//", i):
            end = text.find("\n", i + 2)
            end = n if end < 0 else end
            blank(i, end)
            i = end
        elif text.startswith("/*", i):
            if rust_raw or swift:
                depth, j = 1, i + 2
                while j < n and depth:
                    if text.startswith("/*", j):
                        depth += 1
                        j += 2
                        continue
                    if text.startswith("*/", j):
                        depth -= 1
                        j += 2
                        continue
                    j += 1
                blank(i, j)
                i = j
            else:
                end = text.find("*/", i + 2)
                end = n if end < 0 else end + 2
                blank(i, end)
                i = end
        elif js and text[i] == "/" and starts_regex("".join(view[:i]), i) and js_regex_end(text, i) is not None:
            # A quote inside a regex literal opened a phantom string and a `)`
            # inside one closed the call early, so the body could not be bounded
            # and the first red locked the test `unproven` (BACKLOG §212).
            end = js_regex_end(text, i)
            blank(i, end)
            view[end - 1] = "0"  # the literal is a value, so a `/` after it divides
            i = end
        elif hash_comments and text[i] == "#" and not text.startswith("#[", i):
            end = text.find("\n", i + 1)
            end = n if end < 0 else end
            blank(i, end)
            i = end
        elif rust_raw and text[i] == "'" and not _RUST_CHAR_LITERAL.match(text, i):
            # A lifetime (`&'static str`, `impl<'a>`) or a label (`'outer:`) opens nothing.
            # Read as a quote it swallowed the file up to the next `'`, and every test after
            # a struct field typed `&'static str` was lost to the lock — a peer's 99-test
            # file gave 94, and a new test at its end was locked `unproven` (BACKLOG §271).
            # The quote ITSELF is blanked, not merely skipped: the brace matcher downstream
            # pairs quotes too, and left in place a label's two quotes hid the `{` between
            # them and cut the body before its assertion (Codex, c7da73b).
            out[i] = " "  # a lifetime's or label's quote is blanked for the brace matcher
            i += 1
        elif text[i] in ("'", '"', "`"):
            quote, end = text[i], i + 1
            raw_backtick = go and quote == "`"
            while end < n:
                if not raw_backtick and text[end] == "\\":
                    end += 2
                    continue
                if text[end] == quote:
                    end += 1
                    break
                end += 1
            closed = end > i + 1 and end <= n and text[end - 1] == quote
            blank(i, min(end, n), keep_quotes=closed)
            i = max(end, i + 1)
        else:
            i += 1
    return "".join(out)


def _body_brace_after(masked, after_paren):
    """Index of `{` that opens the body, or None when the signature ends with `;`."""
    depth, i, n = 1, after_paren, len(masked)
    while i < n:
        char = masked[i]
        if char == "(":
            depth += 1
        elif char == ")":
            depth -= 1
        elif depth == 0:
            if char == "{":
                return i
            if char == ";":
                return None
        i += 1
    return None


def _closing_paren(masked, after):
    """Index of the `)` closing the call whose arguments start at `after`, or None."""
    depth, i, n = 1, after, len(masked)
    while i < n:
        char = masked[i]
        if char == "(":
            depth += 1
        elif char == ")":
            depth -= 1
            if depth == 0:
                return i
        i += 1
    return None


def _span_from_paren(text, masked, after_paren):
    """Original `{...}` after a function `(`, or None."""
    brace = _body_brace_after(masked, after_paren)
    if brace is None:
        return None
    end = _matching_js_brace(masked, brace)
    if end is None:
        return None
    return text[brace:end + 1]

def _span_from_first_brace(text, masked, after):
    """Original `{...}` of an inline t.Run func, or None.

    t.Run("name", helper) has no inline func. The first `{` after the comma
    is then a sibling callback or helper's body — both the wrong body.
    Require the next code token to be `func`.
    """
    i, n = after, len(masked)
    while i < n and masked[i] in " \t\r\n":
        i += 1
    if not (masked.startswith("func", i)
            and (i + 4 >= n or not (masked[i + 4].isalnum() or masked[i + 4] == "_"))):
        return None
    brace = masked.find("{", i + 4)
    if brace == -1:
        return None
    end = _matching_js_brace(masked, brace)
    if end is None:
        return None
    return text[brace:end + 1]


def _parse_bdd_string(text, start, php=False):
    """JS/Pest quoted name at `start`. `(decoded, after, interpolated)` or None.

    Same-quote escapes decode; unescaped `${` (backtick) and PHP `"` `$`
    are interpolated (ADR-005 — skip). Go raw backticks are not this walk.
    """
    n = len(text)
    if start >= n or text[start] not in "'\"`":
        return None
    quote = text[start]
    i = start + 1
    out = []
    interpolated = False
    while i < n:
        c = text[i]
        if c == "\n":
            return None
        if c == "\\" and i + 1 < n:
            nxt = text[i + 1]
            if php and quote == "'":
                if nxt in ("\\", "'"):
                    out.append(nxt)
                    i += 2
                    continue
                out.append("\\")
                i += 1
                continue
            if php and quote == '"' and nxt == "$":
                out.append("$")
                i += 2
                continue
            if php and quote == '"':
                mapped = {"n": "\n", "t": "\t", "r": "\r", "v": "\v", "f": "\f", "e": "\x1b", "\\": "\\", '"': '"'}
                if nxt in mapped:
                    out.append(mapped[nxt])
                else:
                    out.append("\\")
                    out.append(nxt)
                i += 2
                continue
            if quote == "`" and nxt == "$":
                out.append("$")
                i += 2
                continue
            if nxt in "\n\r":
                i += 2
                if nxt == "\r" and i < n and text[i] == "\n":
                    i += 1
                continue
            if nxt == "0" and (i + 2 >= n or text[i + 2] not in "0123456789"):
                out.append("\0")
                i += 2
                continue
            out.append({"n": "\n", "t": "\t", "r": "\r", "b": "\b", "f": "\f", "v": "\v"}.get(nxt, nxt))
            i += 2
            continue
        if c == quote:
            return ("".join(out), i + 1, interpolated)
        if php and quote == '"' and c == "$":
            interpolated = True
        if quote == "`" and c == "$" and i + 1 < n and text[i + 1] == "{":
            interpolated = True
        out.append(c)
        i += 1
    return None


def _iter_bdd_calls(text, php=False, in_code=None):
    """Yield `(decoded_name, after_comma)` for each non-interpolated it()/test().

    `in_code`, hasher 2's, skips a head that is not code (ADR-078 F-4); without it
    a head inside a string is a test, which is hasher 1's reading.
    """
    for head in _BDD_CALL_HEAD.finditer(text):
        if in_code is not None and not in_code(head.start()):
            continue
        line = text.rfind("\n", 0, head.start()) + 1
        if re.match(r"\s*(?://|#)", text[line:head.start()]):
            continue
        i = head.end()
        n = len(text)
        while i < n and text[i] in " \t\r\n":
            i += 1
        parsed = _parse_bdd_string(text, i, php=php)
        if parsed is None:
            continue
        name, after, interpolated = parsed
        if interpolated:
            continue
        if any(ch in name for ch in "\n\t\r"):
            continue
        j = after
        while j < n and text[j] in " \t\r\n":
            j += 1
        if j >= n or text[j] != ",":
            continue
        yield name, j + 1


def _iter_bdd_names(text, php=False, in_code=None):
    """Quoted names passed to bare test()/it(."""
    seen = set()
    for name, _after in _iter_bdd_calls(text, php=php, in_code=in_code):
        if name in seen:
            continue
        seen.add(name)
        yield name


def _iter_php_function_tests(text):
    """PHPUnit class methods: test*, #[Test], @test docblock. Yields (name, after `(`)."""
    masked = _mask_lock_noncode(text, hash_comments=True, heredocs=True)
    seen = set()
    for class_match in _PHP_CLASS_OPEN.finditer(masked):
        start = class_match.end() - 1
        end = _matching_js_brace(masked, start)
        if end is None:
            continue
        body = masked[start:end + 1]
        orig = text[start:end + 1]
        for fn in _PHP_FUNC_TEST.finditer(body):
            name = fn.group(1)
            if name in seen:
                continue
            seen.add(name)
            yield name, start + fn.end()
        for fn in _PHP_ATTR_TEST.finditer(body):
            name = fn.group(1)
            if name in seen:
                continue
            seen.add(name)
            yield name, start + fn.end()
        for fn in _PHP_DOCBLOCK_TEST.finditer(orig):
            name = fn.group(1)
            if name in seen:
                continue
            seen.add(name)
            yield name, start + fn.end()


def _iter_rust_fn_tests(text):
    """`#[test]` / `#[tokio::test]` fn. Yields (name, after `(`)."""
    masked = _mask_lock_noncode(text, rust_raw=True)
    seen = set()
    for match in _RUST_TEST_FN.finditer(masked):
        name = match.group(1)
        if name in seen:
            continue
        seen.add(name)
        yield name, match.end()


def _iter_sh_tests(text):
    """Shell `test_*` / `function test_*` at line start. Yields (name, brace)."""
    masked = _mask_lock_noncode(text, hash_comments=True)
    seen = set()
    for match in _SH_TEST_FN.finditer(masked):
        name = match.group(1) or match.group(2)
        if name in seen:
            continue
        seen.add(name)
        yield name, match.end() - 1


def _swift_literal_scan(text, i):
    """(end, interpolations) for the Swift string literal opening at `text[i]`, or None.

    Raw strings (`#"…"#`, and triple-quoted ones behind `##`) close on the
    quote plus the same number of `#`, and escape with a backslash plus that
    many `#`. An interpolation (backslash, then `(`) is an expression: its
    nested literals, regex literals and comments are skipped before its
    parentheses are counted, so neither a `"}"` nor a `/* ) */` inside it ends
    the outer literal. `interpolations` holds the (start, end) of each
    expression's text. A triple quote not followed by a line break is an empty
    literal then a quote, as in the grammar. An unterminated single-line
    literal stops at the line break; a multi-line one runs to the end.
    """
    opening = _SWIFT_LITERAL_OPEN.match(text, i)
    if not opening:
        return None
    n = len(text)
    hashes, delim = opening.group(1), opening.group(2)
    j = opening.end()
    if delim == '"""' and not re.match(r"[ \t]*(?:\n|$)", text[j:j + 256]):
        delim, j = '"', i + len(hashes) + 1
    closer, escape = delim + hashes, "\\" + hashes
    interpolations = []
    while j < n:
        if text.startswith(escape, j):
            k = j + len(escape)
            if k < n and text[k] == "(":
                start, depth, k = k + 1, 1, k + 1
                while k < n and depth:
                    skipped = _swift_expression_skip(text, k)
                    if skipped is not None:
                        k = skipped
                        continue
                    if text[k] == "(":
                        depth += 1
                    elif text[k] == ")":
                        depth -= 1
                    k += 1
                interpolations.append((start, k - 1 if depth == 0 else k))
                j = k
                continue
            j = k + 1
            continue
        if text.startswith(closer, j):
            return j + len(closer), interpolations
        if delim == '"' and text[j] == "\n":
            return j, interpolations
        j += 1
    return n, interpolations


def _swift_expression_skip(text, k):
    """Index past a literal, regex literal or comment at `text[k]` in Swift code, or None."""
    literal = _swift_literal_scan(text, k)
    if literal is not None:
        return literal[0]
    if text.startswith("//", k):
        end = text.find("\n", k)
        return len(text) if end == -1 else end
    if text.startswith("/*", k):
        depth, j = 1, k + 2
        while j < len(text) and depth:
            if text.startswith("/*", j):
                depth, j = depth + 1, j + 2
            elif text.startswith("*/", j):
                depth, j = depth - 1, j + 2
            else:
                j += 1
        return j
    return _swift_regex_end(text, k)


def _swift_regex_end(text, i):
    """Index just past an extended `#/…/#` regex literal at `text[i]`, or None.

    It closes on an unescaped `/` plus the same number of `#` and may span lines;
    unterminated, it runs to the end, so the brace matcher fails closed. A bare
    `/…/` is NOT recognised here: telling it from division needs the type
    checker (`total!/f(x)` is division, `if /[}]/ ~= s` is a regex), so the
    extractor refuses a body that might hold one (`_swift_ambiguous_slash`).
    """
    opening = _SWIFT_REGEX_OPEN.match(text, i)
    if not opening:
        return None
    n = len(text)
    hashes, j = opening.group(1), opening.end()
    while j < n:
        if text[j] == "\\":
            j += 2
            continue
        if text.startswith("/" + hashes, j):
            return j + 1 + len(hashes)
        j += 1
    return n


def _swift_code_view(text):
    """`text` with Swift comments, literal text and `#/…/#` regexes blanked, offsets kept.

    Unlike `_mask_lock_noncode`, an interpolation's expression inside a literal
    stays visible (recursively viewed), because a regex literal or a comment
    can sit inside `\\(…)` and must be seen by `_swift_ambiguous_slash`.
    """
    out, i, n = list(text), 0, len(text)

    def blank(start, end):
        for j in range(start, end):
            if out[j] != "\n":
                out[j] = " "

    while i < n:
        literal = _swift_literal_scan(text, i)
        if literal is not None:
            end, interpolations = literal
            cursor = i
            for start, stop in interpolations:
                blank(cursor, start)
                out[start:stop] = _swift_code_view(text[start:stop])
                cursor = stop
            blank(cursor, end)
            i = end
            continue
        skipped = _swift_expression_skip(text, i)
        if skipped is not None:
            blank(i, skipped)
            i = skipped
            continue
        i += 1
    return "".join(out)


def _swift_normalize(text):
    """Whitespace-collapsed Swift for the digest, with every literal kept byte-for-byte.

    The shared per-line collapse would turn `"a  b"` into `"a b"`, so an
    assertion's expected string could change without moving the hash. Outside
    literals, runs of spaces and tabs become one space and blank lines and line
    edges are dropped, as for every other language.
    """
    out, i, n, start = [], 0, len(text), 0

    def code(chunk):
        chunk = re.sub(r"[ \t]+", " ", chunk)
        return re.sub(r" ?\n[ \n]*", "\n", chunk)

    while i < n:
        literal = _swift_literal_scan(text, i)
        end = literal[0] if literal is not None else (
            _swift_regex_end(text, i) or _swift_bare_regex_end(text, i))
        if end is None:
            i += 1
            continue
        out.append(code(text[start:i]))
        out.append(text[i:end])
        i = start = end
    out.append(code(text[start:]))
    return "".join(out).strip()


def _swift_bare_regex_end(text, i):
    """Index past a same-line `/…/` at `text[i]` that COULD be a bare regex, or None.

    A candidate opens on `/` followed by a character that is neither whitespace
    nor the second character of a comment opener, and closes on the next
    unescaped `/` on the same line; the scan gives up at `//` or `/*`, which a
    bare regex cannot hold unescaped. Division such as `8/2/2` is a candidate
    too: callers keep a candidate verbatim or inspect it, never trust it.
    """
    if text[i:i + 1] != "/" or text[i + 1:i + 2] in ("", " ", "\t", "\n", "/", "*"):
        return None
    j, n = i + 1, len(text)
    while j < n and text[j] != "\n":
        if text[j] == "\\":
            j += 2
            continue
        if text.startswith("//", j) or text.startswith("/*", j):
            return None
        if text[j] == "/":
            return j + 1
        j += 1
    return None


def _swift_ambiguous_slash(text):
    """True when a code `/` in a Swift source might open a bare regex literal.

    Telling `/…/` from division needs the type checker (`total!/f(x)` is
    division, `if /[}]/ ~= s` is a regex), and a regex can hold characters the
    masker would misread. A code `/` — seen through `_swift_code_view`, so one
    inside an interpolation counts — that opens a `_swift_bare_regex_end`
    candidate is ambiguous when the candidate's content holds a brace, a
    backslash, a quote of either kind or a backtick. The whole file is then refused (UNPROVEN)
    rather than hashed on a boundary nobody can vouch for. `a / b`, `8/2*3`,
    `8/2; }`, `8/2/2` and `8/2 } // note` never refuse; candidates that do not
    refuse are kept verbatim in the digest (`_swift_normalize`).
    """
    view = _swift_code_view(text)
    for i, char in enumerate(view):
        if char != "/":
            continue
        end = _swift_bare_regex_end(text, i)
        if end is not None and any(mark in text[i + 1:end - 1] for mark in "{}\\\"'`"):
            return True
    return False

def _swift_balanced_parens_end(masked, i):
    """Index just past the `)` matching `masked[i] == '('`, or None."""
    depth, n = 0, len(masked)
    while i < n:
        if masked[i] == "(":
            depth += 1
        elif masked[i] == ")":
            depth -= 1
            if depth == 0:
                return i + 1
        i += 1
    return None


def _iter_swift_tests(text):
    """Swift Testing `@Test` funcs and XCTest `func test*()`, every occurrence.

    Yields (name, after `(`) in source order, a name once per declaration: two
    suites in one file may both declare `probe`, and the body is then the
    join of every declaration's body. A backticked name is yielded without
    its backticks.
    """
    masked = _mask_lock_noncode(text, swift=True)
    found = []
    for attr in _SWIFT_TEST_ATTR.finditer(masked):
        i = attr.end()
        while True:
            while i < len(masked) and masked[i] in " \t\r\n":
                i += 1
            if masked.startswith("(", i):
                i = _swift_balanced_parens_end(masked, i)
                if i is None:
                    break
                continue
            other = re.match(
                r"@[ \t]*`?\w+`?(?:[ \t\r\n]*\.[ \t\r\n]*`?\w+`?)*", masked[i:])
            if other:
                i += other.end()
                continue
            modifier = _SWIFT_MODIFIER.match(masked, i)
            if modifier:
                i = modifier.end()
                continue
            break
        if i is None:
            continue
        fn = re.match(
            r"func[ \t\r\n]+(`?)(\w+)\1[ \t\r\n]*(?:<[^>{]*>)?[ \t\r\n]*\(",
            masked[i:])
        if fn:
            found.append((attr.start(), fn.group(2), i + fn.end()))
    for fn in _SWIFT_XCTEST_FN.finditer(masked):
        found.append((fn.start(), fn.group(2), fn.end(3)))
    declared = set()
    for at, name, after_paren in sorted(found):
        if after_paren in declared:
            continue
        declared.add(after_paren)
        yield name, after_paren

def extract_test_body(text, name, python=False, go=False, php=False, rust=False,
                      shell=False, swift=False, before_regex_masking=False, options_as_body=False,
                      hasher=1, ts=False, jsx=False):
    """Best-effort body of `name`, or None.

    `before_regex_masking` reproduces the JavaScript extraction as it was before
    regex literals were masked (BACKLOG §212), and `options_as_body` as it was
    before an options object was told apart from the callback (BACKLOG §305), so a
    lock recorded then can be told apart from a test that changed since. Neither
    decides anything else.
    """
    if python:
        span = _python_functions(text)[1].get(name)
        return text[span[0]:span[1]] if span is not None else None
    if go:
        masked = _mask_lock_noncode(text, go=True)
        for found, after_paren in _iter_go_func_tests(text):
            if found != name:
                continue
            return _span_from_paren(text, masked, after_paren)
        for found, after_paren in _iter_go_method_tests(text):
            if found != name:
                continue
            return _span_from_paren(text, masked, after_paren)
        for found, after_paren in _iter_go_t_runs(text):
            if found != name:
                continue
            return _span_from_first_brace(text, masked, after_paren)
        return None
    if rust:
        masked = _mask_lock_noncode(text, rust_raw=True)
        for found, after_paren in _iter_rust_fn_tests(text):
            if found != name:
                continue
            return _span_from_paren(text, masked, after_paren)
        return None
    if swift:
        if _swift_ambiguous_slash(text):
            return None
        masked = _mask_lock_noncode(text, swift=True)
        spans = [_span_from_paren(text, masked, after_paren)
                 for found, after_paren in _iter_swift_tests(text) if found == name]
        # A declaration of the name that discovery did not recognise as a test
        # (an attribute spelling not modelled here) must not leave a partial
        # lock that looks complete.
        declared = len(re.findall(
            r"\bfunc\s+`?" + re.escape(name) + r"`?\s*[<(]", masked))
        if not spans or len(spans) != declared or any(span is None for span in spans):
            return None
        return "\n".join(spans)
    if shell:
        masked = _mask_lock_noncode(text, hash_comments=True, shell_heredocs=True)
        for found, brace in _iter_sh_tests(text):
            if found != name:
                continue
            end = _matching_js_brace(masked, brace)
            if end is None:
                return None
            return text[brace:end + 1]
        return None
    if php:
        masked = _mask_lock_noncode(text, hash_comments=True, heredocs=True)
        for found, after_paren in _iter_php_function_tests(text):
            if found != name:
                continue
            return _span_from_paren(text, masked, after_paren)
    if hasher >= 2 and not php:
        # Hasher 2 (ADR-078): only a head in code, bounded on the lexer's view; hasher 3
        # reads that view with JSX for a JSX-capable file (ADR-083).
        masked = _js_lex(text, ts, jsx)[0]
        for found, after in _iter_bdd_calls(text, in_code=_h2_in_code(text, ts, jsx)):
            if found != name:
                continue
            return bdd_callback_body(text, after, masked=masked)
        return None
    for found, after in _iter_bdd_calls(text, php=php):
        if found != name:
            continue
        return bdd_callback_body(text, after, php=php, js=not before_regex_masking,
                                 options=not (before_regex_masking or options_as_body))
    return None


def bdd_callback_body(text, after, php=False, js=True, options=True, masked=None):
    """Body of the callback that follows a BDD test's `name,` at `after`, or None.

    Bounded to that call. An unbounded find("{") lands in the NEXT test's block
    when the callback is an arrow with an expression body (Pest `fn () =>`, JS
    `() => expect(...)`), and whoever asked then reads the wrong body — the
    lock followed it, and adr-lint's can-fail check read the neighbour's
    assertions as this test's. Scanning at paren depth 0 from the callback's
    head, the first of `{` or `=>` decides: `=> {` and a bare `{` open a block
    body; `=> expr` is an expression body running to the call's `)`. A `)` at
    depth 0 before either means the call closed with no body (`test('x',
    helper)`). Both are the ORIGINAL slice (ADR-050).

    An options object directly after the name — node:test and vitest take
    `test(name, { skip }, fn)` — is an ARGUMENT, not the body. Its `{` was the
    first at depth 0, so the lock hashed the options and never the test, and the
    can-fail check read no assertion in tests that have them: measured 2026-09-26,
    deleting every assertion from such a locked test left adr-lint's output
    byte-identical (BACKLOG §305). So an object at depth 0 after a `,` is an
    ARGUMENT — options before the callback, or after a named one (`fn, { timeout }`)
    — and after a `:` a TypeScript return type; each is skipped whole, and a call
    that closes with no callback left is UNPROVEN (Codex review of 3.0.1).

    A regex literal is masked for JavaScript, so a `)` or a quote inside one no
    longer ends the call or opens a string (BACKLOG §212). A `/` left in the
    masked text is a division, or a regex the operand rule could not place; a
    truncated expression must not get a proven hash, so such a slice is still
    refused — UNPROVEN, never a prefix.
    """
    if masked is None:
        masked = _mask_lock_noncode(text, hash_comments=php, heredocs=php, js=js and not php)
    n = len(masked)
    depth, i, brace = 0, after, None
    while i < n and brace is None:
        c = masked[i]
        if c == "(":
            depth += 1
        elif c == ")":
            if depth == 0:
                return None
            depth -= 1
        elif depth == 0 and c == "{":
            back = i - 1
            while back >= 0 and masked[back].isspace():
                back -= 1
            if options and back >= 0 and masked[back] in ",:":
                end = _matching_js_brace(masked, i)
                if end is None:
                    return None
                i = end + 1
                continue
            brace = i
        elif depth == 0 and masked.startswith("=>", i):
            i += 2
            while i < n and masked[i] in " \t\r\n":
                i += 1
            if i < n and masked[i] == "{":
                brace = i
            else:
                close = _closing_paren(masked, i)
                if close is None:
                    return None
                # A `/` still visible here is a division or a regex the operand
                # rule could not place, and either can end the call at the wrong
                # `)` — `/\)/` leaves nothing unbalanced to notice. No boundary can
                # be established, so refuse — UNPROVEN.
                if "/" in masked[i:close]:
                    return None
                return text[i:close].strip()
            continue
        i += 1
    if brace is None:
        return None
    end = _matching_js_brace(masked, brace)
    if end is None:
        return None
    return text[brace:end + 1]



def _legacy_digest(root, rel, name, **legacy):
    """The digest a JavaScript test body had under an earlier extraction, or None.

    `legacy` names which one (`extract_test_body`'s `before_regex_masking` or
    `options_as_body`). None when the file cannot be read, is not a
    JavaScript-family test file, or that extraction found no body — each means
    "cannot say", never "moved".
    """
    path = None if root is None else Path(root, *rel.split("/"))
    if path is None or path.suffix.lower() not in (".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx"):
        return None
    source = _read_file(path)
    if source is None:
        return None
    body = extract_test_body(source, name, **legacy)
    return None if body is None else body_digest(body)


def _read_file(path):
    try:
        # A FIFO where a Tests-row file belongs waited here, for adr-lint and adr-verify alike
        # (BACKLOG §319's addendum). Anything but a regular file is None, the answer a missing
        # file and a directory already got.
        if not path.is_file():
            return None
        return path.read_text(encoding="utf-8")
    # A file this reader cannot decode (UTF-16, binary) is could-not-read, the answer an
    # unreadable one gets: its locked names are unproven. It raised a traceback out of every
    # gate whose lock named it (BACKLOG §350 C1, a Windows corpus-chaos run of 3.8.3).
    except (OSError, UnicodeDecodeError):
        return None


# The files hasher 2 reads with `_js_lex` (ADR-078 F-3); every other file it reads as
# hasher 1 did. TypeScript is flagged, because a `/` after `>` is ambiguous there.
_H2_JS_SUFFIXES = {".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx", ".mts", ".cts"}
_H2_TS_SUFFIXES = {".ts", ".tsx", ".mts", ".cts"}
# The hashers a lock may name. A lock naming any other is UNPROVEN (ADR-078 F-9). Hasher 3
# is hasher 2 with JSX for a JSX-capable file (ADR-083).
LOCK_HASHERS = (1, 2, 3)


# One reading of one file's text: every name it declares, with its body's digest, or None
# where no body could be bounded. Pure, so memoised on the text itself, which no edit can
# leave stale: `adr-next` takes a snapshot per task, the tasks of one record name the same
# test file, and 3.4.0's session start read and hashed one 3,800-line test file once per
# task — 2.4 s where 3.3.0 took 0.9 s, measured 2026-10-01.
@lru_cache(maxsize=32)
def _file_lock_digests(source, python, go, php, rust, shell, swift, hasher, ts, jsx=False):
    reading = {"hasher": hasher, "ts": ts, "jsx": jsx}
    if hasher >= 2 and not any((python, go, php, rust, shell, swift)):
        # Retain the first registration, even when its callback cannot be bounded.
        masked = _js_lex(source, ts, jsx)[0]
        digests = {}
        for name, after in _iter_bdd_calls(source, in_code=_h2_in_code(source, ts, jsx)):
            if name not in digests:
                body = bdd_callback_body(source, after, masked=masked)
                digests[name] = None if body is None else body_digest(body, **reading)
        return tuple(digests.items())
    out = []
    for name in extract_test_names(
            source, python=python, go=go, php=php, rust=rust, shell=shell,
            swift=swift, **reading):
        body = extract_test_body(
            source, name, python=python, go=go, php=php, rust=rust,
            shell=shell, swift=swift, **reading)
        out.append((name, None if body is None else body_digest(
            body, python=python, php=php, shell=shell, rust=rust,
            swift=swift, go=go, **reading)))
    return tuple(out)


def _jsx_changes_reading(path, source):
    """Whether JSX changes how a JSX-capable file reads: its lexing differs with JSX (ADR-083 F-4)."""
    if path is None or source is None or path.suffix.lower() not in JSX_SUFFIXES:
        return False
    ts = path.suffix.lower() in _H2_TS_SUFFIXES
    return _js_lex(source, ts, False)[1:3] != _js_lex(source, ts, True)[1:3]


def snapshot_lock(root, tests_rows, hasher=None):
    """Canonical lock map: check value plus every extractable name in Tests files.

    `hasher` is the reading the map is taken with. None, for every new lock, takes 3
    when JSX changes how a locked file reads and 2 otherwise, so a lock over JSX-free
    files reads as ADR-078's did (ADR-083 F-4). 1, 2 or 3 read a lock recorded earlier
    the way it was taken (ADR-078 F-1).
    """
    check = declared_check(root)
    bodies = {}
    unproven = set()
    seen_files = []
    for _name, rel in tests_rows:
        if rel not in seen_files:
            seen_files.append(rel)
    named = {(rel, name) for name, rel in tests_rows}
    files = []
    # A Tests-row file that is THERE but could not be read (not UTF-8, or one this process may not
    # open, such as a file another program holds on Windows) is told apart from one that is gone:
    # both are unproven here, and lock_findings must not call the first "vanished" (a Windows
    # corpus-chaos run of 3.8.5: a UTF-16 test file got "vanished — done is refused" on 5 records).
    unreadable = set()
    for rel in seen_files:
        path = None if root is None else Path(root, *rel.split("/"))
        source = None if path is None else _read_file(path)
        if source is None and path is not None and _present(path):
            unreadable.add(rel)
        files.append((rel, path, source))
    if hasher is None:
        hasher = 3 if any(_jsx_changes_reading(path, source) for _rel, path, source in files) else 2
    for rel, path, source in files:
        if source is None:
            for n, r in tests_rows:
                if r == rel:
                    unproven.add((rel, n))
            continue
        python = path.suffix.lower() == ".py"
        go = path.suffix.lower() == ".go"
        php = path.suffix.lower() == ".php"
        rust = path.suffix.lower() == ".rs"
        shell = path.suffix.lower() in (".sh", ".bash")
        swift = path.suffix.lower() == ".swift"
        suffix = path.suffix.lower()
        for name, digest in _file_lock_digests(
                source, python, go, php, rust, shell, swift,
                hasher if suffix in _H2_JS_SUFFIXES else 1, suffix in _H2_TS_SUFFIXES,
                hasher >= 3 and suffix in JSX_SUFFIXES):
            if digest is None:
                if (rel, name) in named:
                    unproven.add((rel, name))
                continue
            bodies[(rel, name)] = digest
        for n, r in tests_rows:
            if r == rel and (rel, n) not in bodies:
                unproven.add((rel, n))
    return {"check": check, "bodies": bodies, "unproven": unproven, "hasher": hasher, "unreadable": unreadable}


def _present(path):
    """Whether a regular file is there. A lookup that itself failed says yes: could not look is
    not gone, and only "gone" licenses "vanished". `os.stat`, not `Path.is_file`: from Python
    3.13 `is_file` swallows every OSError, so a directory above the file that this process may
    not search read as "gone" (the stand-in review of 3.8.6)."""
    try:
        mode = os.stat(path).st_mode
    except (FileNotFoundError, NotADirectoryError):
        return False
    except OSError:
        return True
    return stat.S_ISREG(mode)


def os_reason(exc):
    """Why a file could not be read, in words, and never the path it failed on.

    `str(exc)` is `[Errno 13] Permission denied: '<absolute path>'`, which every gate printed:
    a home path in the reason (BACKLOG §350 F3), and, for a file another process holds open on
    Windows, "Permission denied", which points at ACLs (C3). Python raises that sharing violation
    as a PermissionError carrying `winerror` 32.
    """
    if getattr(exc, "winerror", None) == 32:
        return "held open by another process (a Windows sharing violation)"
    return exc.strerror or str(exc) or type(exc).__name__


def _same_file(root, a, b):
    """Whether two repository-relative spellings reach one file. Could not look is no."""
    try:
        return os.path.samefile(Path(root, *a.split("/")), Path(root, *b.split("/")))
    except (OSError, TypeError):
        return False


def git_root(d):
    """The repository `d` is in, looked for along the path AS LISTED, then git's own answer.

    `git -C <d> rev-parse --show-toplevel` answers for the directory a link points at: a task
    directory that was a junction leaving the tree got the target's repository, or none, so its
    declared check "could not be read" and done tasks read as READY (BACKLOG §350 C2, Windows runs
    of 3.8.3). The `.git` found on the way up is returned by its real path, which is the form
    git's answer always had, so callers compare it with resolved paths as before.
    """
    start = Path(os.path.abspath(d))
    for candidate in (start, *start.parents):
        try:
            if (candidate / ".git").exists():
                return Path(os.path.realpath(candidate))
        except OSError:
            break
    try:
        r = subprocess.run(["git", "-C", str(d), "rev-parse", "--show-toplevel"],
                           capture_output=True, text=True, timeout=10,
                           encoding="utf-8", errors="replace", env=git_read_env(), **NO_WINDOW)
        if r.returncode == 0:
            return Path(r.stdout.strip())
    except Exception:
        pass
    return None


@lru_cache(maxsize=None)
def _object_format(root):
    try:
        r = subprocess.run(["git", "-C", root, "rev-parse", "--show-object-format"],
                           capture_output=True, text=True, timeout=10,
                           encoding="utf-8", errors="replace", env=git_read_env(), **NO_WINDOW)
    except Exception:
        return None
    # Only git's two words are an answer. A git older than the flag echoes an option it does not
    # know back at exit 0, so exit 0 alone is not an answer (CLAUDE.md §16).
    answer = r.stdout.strip()
    return answer if r.returncode == 0 and answer in ("sha1", "sha256") else None


def object_format(root):
    """`sha1` or `sha256` for the repository at `root`, or None when git could not say.

    One bounded `git rev-parse --show-object-format`, cached per root, so a corpus of many records
    pays it once. None is could-not-look, and `sha_fits` then accepts every width (ADR-005).
    """
    if root is None:
        return None
    return _object_format(str(root))


def sha_fits(sha, object_format):
    """Whether a row's sha is one git could print in a repository of `object_format` (ADR-088 T1).

    A SHA-1 name is 40 hex characters, and `git rev-parse --short=41` prints 40 there, so a wider sha
    in a SHA-1 repository was not written by git. `no-git`, and a line with no sha field (None),
    always fit; so does any width when the format is `sha256` or could not be read.
    """
    if sha is None or sha == "no-git" or object_format != "sha1":
        return True
    return len(sha.rstrip("*")) <= 40


def row_sha(row):
    """The sha field of a Verification Log row (`- date · sha · …`), or None."""
    fields = row.strip().split(" · ")
    return fields[1] if len(fields) > 2 else None


def _is_link(path):
    """Whether a directory entry is a symlink or a Windows junction. A lookup that failed says yes:
    a walk that cannot tell does not enter."""
    try:
        if path.is_symlink():
            return True
        isjunction = getattr(os.path, "isjunction", None)  # Python 3.12+; off Windows always False
        return bool(isjunction and isjunction(path))
    except OSError:
        return True


class NotARegularFile(OSError):
    """A path that exists and is not a regular file: a directory, a FIFO, a socket, a device. It is
    never opened, because opening a FIFO with no writer blocks the reader until it is killed
    (BACKLOG §319, ADR-092 Decision 10)."""


class NotText(OSError):
    """A regular file whose text holds a NUL byte, so it is not text a record reader can read."""


def regular_file_problem(path):
    """Why `path` may not be opened as a file, in words, or None: a path that exists and is not a
    regular file. Asked with `os.stat`, which follows links and never opens. A missing path is
    None, left to the open that raises for it."""
    try:
        mode = os.stat(path).st_mode
    except OSError:
        return None
    return None if stat.S_ISREG(mode) else "not a regular file"


def special_file_problem(path):
    """Why a walked path that is not a directory cannot be read as a file, in words, or None: it exists
    and is not a regular file (a FIFO, a socket, a device), or asking about it failed. A regular file, a
    directory and an absent path (a dangling link) are None. A walk's caller that filters with
    `is_file()` drops exactly these in silence, which sealed an archive unit without its FIFO
    attachment and swept a corpus past a FIFO task (a gpt-6.1-sol review of ADR-092's execution,
    findings 7 and 8); the caller names them instead. Asked with `os.stat`, which never opens."""
    try:
        mode = os.stat(path).st_mode
    except FileNotFoundError:
        return None
    except OSError as exc:
        return os_reason(exc)
    return None if stat.S_ISREG(mode) or stat.S_ISDIR(mode) else "not a regular file"


def read_regular(path):
    """The text of a regular file, decoded as every gate decodes one. Raises `NotARegularFile` for a
    path that is not one, before it is opened, and `OSError` for a read that failed. Every read in
    the record class goes through it, an attachment's attribution included (ADR-092 Decision 10)."""
    problem = regular_file_problem(path)
    if problem:
        raise NotARegularFile(None, problem, str(path))
    return Path(path).read_text(errors="replace", encoding="utf-8")


def read_record_text(path):
    """`read_regular`, refusing also a text holding a NUL byte: a binary or UTF-16 file's ASCII
    Status line is not a record's Status (ADR-092 Decision 10). Used only where a file is read AS a
    record; an attachment is attributed and sealed raw through `read_regular`."""
    text = read_regular(path)
    if "\x00" in text:
        raise NotText(None, "it holds a NUL byte, so it is not text a record reader can read", str(path))
    return text


def _list_directory(directory):
    return directory.iterdir()


def walk(root, pattern="*", is_link=_is_link, unlisted=None, list_dir=None, inspect=None):
    """`Path(root).rglob(pattern)`, except that it never enters a symlink or a junction.

    `rglob` enters a Windows junction, which pathlib does not take for a symlink: a junction under
    `docs/adr` that pointed back at it made `adr-debt docs/adr` run until it was killed at 300 s
    (a Windows corpus-chaos run of 3.8.5, BACKLOG §350 C7). A link itself is yielded when its name
    matches, as rglob yields one, and is never entered. The pattern is matched per name with the
    platform's case rule, as rglob matches it. `is_link` is the seam a test sets, since a junction
    cannot be made off Windows.

    A directory whose listing raised is appended to `unlisted` when the caller passes a list, so a
    walk that could not see all of its tree can say so (ADR-092 Decision 10, ADR-005); a caller that
    passes none gets the old silence. `list_dir` is the listing seam a test sets to make one
    directory fail on every platform (tests/helpers/unlistable.py), since `chmod 000` stops no
    listing on Windows or as root.

    A listed entry that cannot be inspected (a directory that may be listed but not searched answers
    EACCES for every child) is appended to `unlisted` too: whether a tree is below it is unknown, and
    `is_dir()` suppressed the error, so the walk went on as if it held nothing (a gpt-6.1-sol review of
    ADR-092's execution, finding 6). `inspect` is the seam a test sets to make one entry fail anywhere.
    """
    list_dir = list_dir or _list_directory
    inspect = inspect or os.lstat
    stack = [Path(root)]
    while stack:
        directory = stack.pop()
        try:
            entries = sorted(list_dir(directory))
        except OSError:
            if unlisted is not None:
                unlisted.append(directory)
            continue
        below = []
        for entry in entries:
            if fnmatch.fnmatch(entry.name, pattern):
                yield entry
            try:
                mode = inspect(entry).st_mode
            except FileNotFoundError:
                # Gone between the listing and the look: nothing is below it to miss.
                continue
            except OSError:
                if unlisted is not None:
                    unlisted.append(entry)
                continue
            # `lstat`: a link is never entered, and `is_link` also catches a junction.
            if stat.S_ISDIR(mode) and not is_link(entry):
                below.append(entry)
        stack.extend(reversed(below))


def _lock_payload(snap):
    """Canonical payload + sha256 of it.

    A hasher-1 map encodes byte for byte as every lock before hasher 2 did. Any
    other names its hasher in its check record (`check@2`), which a reader that
    predates it cannot read — and so refuses as a lock it could not read, rather
    than comparing it under hasher 1 (ADR-078 F-11).
    """
    lines = []
    hasher = snap.get("hasher", 1)
    key = "check" if hasher == 1 else f"check@{hasher}"
    check = snap["check"]
    if check is None:
        lines.append(f"{key}\tabsent")
    elif check == "unproven":
        lines.append(f"{key}\tunproven")
    else:
        lines.append(f"{key}\t" + hashlib.sha256(check.encode("utf-8")).hexdigest())
    for (rel, name), digest in sorted(snap["bodies"].items()):
        lines.append(f"body\t{rel}\t{name}\t{digest}")
    for rel, name in sorted(snap["unproven"]):
        lines.append(f"unproven\t{rel}\t{name}")
    payload = "\n".join(lines).encode("utf-8")
    return hashlib.sha256(payload).hexdigest(), payload


def encode_lock(snap):
    digest, payload = _lock_payload(snap)
    token = base64.urlsafe_b64encode(payload).decode("ascii").rstrip("=")
    return digest, token


def decode_lock(token):
    pad = "=" * ((4 - len(token) % 4) % 4)
    try:
        raw = base64.urlsafe_b64decode(token + pad)
        text = raw.decode("utf-8")
    except (ValueError, UnicodeError):
        return None
    return _decode_payload(text)


def _decode_payload(text):
    """The lock map a canonical payload holds, or None (`encode_lock`'s inverse, from its text)."""
    check, bodies, unproven, hasher, checks = None, {}, set(), 1, 0
    for line in text.split("\n"):
        parts = line.split("\t")
        if not parts:
            continue
        keyed = re.fullmatch(r"check@([0-9]+)", parts[0])
        if parts[0] == "check" and len(parts) == 2:
            check, checks = parts[1], checks + 1
        elif keyed and len(parts) == 2:
            check, hasher, checks = parts[1], int(keyed.group(1)), checks + 1
        elif parts[0] == "body" and len(parts) == 4:
            bodies[(parts[1], parts[2])] = parts[3]
        elif parts[0] == "unproven" and len(parts) == 3:
            unproven.add((parts[1], parts[2]))
    # A UTF-8 payload with no check record is not a lock (Codex: `eA` → `x`), and one
    # with two says two things about which hasher took it (Codex review of 01443dd).
    if checks != 1:
        return None
    return {"check": check, "bodies": bodies, "unproven": unproven, "hasher": hasher}


def write_lock_sidecar(root, corpus, digest, payload):
    """Write a lock's payload to `<corpus>/locks/<digest>.lock` and return its repository-relative path (ADR-129 T2).

    Before the row: a row never names a file that was not written. Content-addressed, so a payload two tasks share is
    one file. `locks/.gitattributes` holds the bytes at LF in any corpus, since the sha is over them. Raises OSError when
    the directory cannot be written; the caller then records no row."""
    locks = Path(corpus) / "locks"
    locks.mkdir(parents=True, exist_ok=True)
    attributes = locks / ".gitattributes"
    if not attributes.exists():
        attributes.write_bytes(b"* text eol=lf\n")
    target = locks / f"{digest}.lock"
    if not target.exists() or target.read_bytes() != payload:
        partial = locks / f".{digest}.{os.getpid()}.part"
        partial.write_bytes(payload)
        os.replace(partial, target)
    return Path(os.path.relpath(target.resolve(), Path(root).resolve())).as_posix()


def lock_sidecar_suffix(snap, root, corpus):
    """The row's lock field for a sidecar lock: the sha and the file it names, the file written first."""
    digest, payload = _lock_payload(snap)
    # Percent-encoded, so a corpus whose path holds a space or a `·` still fits the row's field (the review of c0c7eaeb).
    rel = urllib.parse.quote(write_lock_sidecar(root, corpus, digest, payload), safe="/")
    return f" · test-lock-sha256:{digest} · test-lock-file:{rel}"


def first_red_lock_suffix(text, root, corpus=None):
    """Suffix for the first TDD-red row, or empty when a lock already exists. With `corpus`, the lock is a sidecar."""
    if vlog_has_test_lock(text, object_format(root)):
        return ""
    snap = snapshot_lock(root, tests_table_rows(text))
    if corpus is not None:
        return lock_sidecar_suffix(snap, root, corpus)
    digest, token = encode_lock(snap)
    return f" · test-lock-sha256:{digest} · test-lock-b64:{token}"


def lock_suffix_for_run(text, root, code, corpus=None):
    """First-red lock, or a recovery lock on a later row when the log still has none.

    A first-ever green (empty log, exit 0) is not first-red and must not lock.
    """
    if code != 0 or vlog_has_red(text, object_format(root)):
        return first_red_lock_suffix(text, root, corpus)
    return ""


def lock_snapshot_suffix(snap, kind, root=None, corpus=None):
    """Current snapshot plus a trailing test-lock-kind (ADR-052). With `corpus`, the lock is a sidecar (ADR-129)."""
    if corpus is not None:
        return f"{lock_sidecar_suffix(snap, root, corpus)} · test-lock-kind:{kind}"
    digest, token = encode_lock(snap)
    return f" · test-lock-sha256:{digest} · test-lock-b64:{token} · test-lock-kind:{kind}"


def moved_lock_bodies(vlog, *, current, root=None):
    """Recorded hashed bodies that vanished or whose digest moved.

    Its one caller, `adr-verify --relock`, refuses first when a Tests-row file is there and could
    not be read, so no body here is "moved" for want of a read (BACKLOG §350 item 1). The lock is
    read from rows whose sha fits `root`'s object format, as `lock_findings` reads it (ADR-088)."""
    _date, recorded = _recorded_lock(vlog, object_format(root), root=root)
    if not recorded or not recorded.get("map"):
        return []
    moved = []
    for (rel, name), digest in (recorded["map"].get("bodies") or {}).items():
        now = current["bodies"].get((rel, name))
        if now is None:
            # The alias `lock_findings` accepts, accepted here too: lint passed a row spelled through
            # a link while `--relock` called the same body moved (a stand-in review of f8d1eaf).
            now = next((d for (r, n), d in current["bodies"].items()
                        if n == name and r != rel and _same_file(root, r, rel)), None)
        if now is None or now != digest:
            moved.append((rel, name))
    return moved


def lock_hasher(vlog, root=None):
    """The hasher that took the log's recorded lock; 1 when it names none (ADR-078).

    None when a lock is recorded and cannot be read: `--relock` then refuses rather
    than read it as hasher 1 and replace it unchecked (Codex review of 01443dd). It
    compares the recorded bodies under this hasher, so a lock taken before hasher 2
    is checked the way it was taken before a hasher-2 lock replaces it (F-8). The
    lock is read from rows whose sha fits `root`'s object format (ADR-088).
    """
    _date, recorded = _recorded_lock(vlog, object_format(root), root=root)
    if recorded is not None and recorded.get("map") is None:
        return None
    return ((recorded or {}).get("map") or {}).get("hasher", 1)


def _vlog_machine_rows(vlog, sha_format=None):
    """Yield (line, match) for each machine row outside a fenced excerpt.

    A row whose sha `sha_fits` rejects for `sha_format` is not one adr-verify wrote, so it is not
    yielded: a lock snapshot carrying one released a moved lock (a Codex review of ADR-088)."""
    fence = None
    for raw in vlog:
        # A fenced excerpt can hold a printed example row. That is output, not
        # a later red (Codex xhigh on 0fad183). Same fence grammar as the walk.
        if fence is None:
            opened = _fence_opened(raw)
            if opened:
                fence = opened
                continue
        else:
            if _fence_closes(raw, fence):
                fence = None
            continue
        line = raw.strip()
        m = _MACHINE.match(line)
        if m and sha_fits(row_sha(line), sha_format):
            yield line, m


def _row_lock_sha(line):
    """The row's TRAILING test-lock-sha256 field, or None.

    Anchored, because `_LOCK_SHA.search` also matched the RECORDED COMMAND: a
    fence whose text happens to contain `test-lock-sha256:<64 hex>` was read as
    a lock, which since the later-red rule could refuse a task whose tests never
    moved. The writer appends the field last (`first_red_lock_suffix`), so the
    end of the line is where a real one is. Optional `test-lock-kind` may
    follow the b64 (ADR-052).
    """
    return re.search(r" · test-lock-sha256:([0-9a-f]{64})"
                     r"(?: · test-lock-b64:[A-Za-z0-9_-]+)?"
                     r"(?: · test-lock-file:[^\s·]+)?"
                     r"(?: · test-lock-kind:(relock|replace))?"
                     r"[ \t]*$", line)

def row_date_problem(line, today=None):
    """Why a log row's date cannot be one adr-verify wrote, or None.

    adr-verify writes today's date. A row dated on a day that does not exist (2026-02-30), or more
    than a day ahead (the day absorbs a clock in another zone), was not written by it, yet linted PASS
    and counted done (BACKLOG §351 23.4, measured again on Windows, 2026-10-06). 1970 is a real date:
    nothing here can tell how early is too early, and that limit is named, not guessed."""
    import datetime
    found = re.match(r"^- (\d{4})-(\d{2})-(\d{2}) · ", line.strip())
    if not found:
        return None
    try:
        day = datetime.date(*(int(part) for part in found.groups()))
    except ValueError:
        return f"is dated {found.group(0)[2:12]}, a day that does not exist"
    if day > (today or datetime.date.today()) + datetime.timedelta(days=1):
        return f"is dated {found.group(0)[2:12]}, after today"
    return None

def vlog_row_is_lock_snapshot(line):
    """True when the row is a --relock/--replace-hashes snapshot, not an Acceptance run."""
    sha = _row_lock_sha(line.strip())
    return bool(sha and sha.group(2))



def _lock_from_row(line, digest, root):
    """The lock map a row carries, why it could not be read, and whether its file is untracked: (map, problem, untracked).

    ADR-129 T1: an inline `test-lock-b64:` decodes as before. A `test-lock-file:<path>` is repository-relative, listed
    against git (CLAUDE.md §8), and its raw bytes, read before any decoding, must hash to the row's sha; anything that
    cannot be shown is a lock that could not be read (ADR-005). An untracked file is read: it is every fresh lock's state
    before its commit, and the caller says to commit it."""
    # Only the row's trailing lock fields: a recorded command may itself hold `test-lock-b64:` or ` · test-lock-file:` text,
    # and a whole-row search read that instead (the verification review of 51d63c95, as `_row_lock_sha` already says).
    tail = _row_lock_sha(line.strip())
    line = line.strip()[tail.start():] if tail else ""
    inline = _LOCK_B64.search(line)
    if inline:
        # Bound by the row's sha like a sidecar: an inline payload edited by hand was otherwise read as the lock (found
        # answering qh-core's port of ADR-129, 2026-10-27; every inline row in this corpus hashed to its sha that day).
        token = inline.group(1)
        try:
            raw = base64.urlsafe_b64decode(token + "=" * ((4 - len(token) % 4) % 4))
        except ValueError:
            return None, "its inline payload is not base64", False
        if hashlib.sha256(raw).hexdigest() != digest:
            return None, "its inline payload does not hash to the row's test-lock-sha256", False
        return decode_lock(token), None, False
    named = _LOCK_FILE.search(line)
    if not named:
        return None, None, False
    raw = named.group(1).replace("\\", "/")
    rel = urllib.parse.unquote(raw)
    if root is None:
        return None, f"its lock file `{rel}` cannot be resolved without the repository", False

    def listed(*flags):
        try:
            run = subprocess.run(["git", "-C", str(root), "ls-files", "-z", *flags, "--", rel], capture_output=True,
                                 timeout=30, env=git_read_env(), **NO_WINDOW)
        except (OSError, subprocess.SubprocessError):
            return None
        return rel.encode("utf-8") in run.stdout.split(b"\0") if run.returncode == 0 else None
    known = listed("--cached", "--others", "--exclude-standard")
    if known is None:
        return None, f"git could not list its lock file `{rel}`", False
    # A path is percent-encoded since f95be254; a raw one with a literal `%` is tried when the decoded one is not there, under
    # the same listing and hash checks (the verification review of f95be254).
    if known is False and rel != raw:
        rel = raw
        known = listed("--cached", "--others", "--exclude-standard")
    if not known:
        return None, f"its lock file `{rel}` is not in the repository (absent, or ignored)", False
    # The file read must be the one git lists: a tracked link carries the link, not the bytes it points at, so a link, or
    # a path that resolves outside the repository, is a lock that could not be read (the review of c0c7eaeb).
    path = Path(root) / rel
    try:
        resolved = path.resolve(strict=True)
        contained = Path(root).resolve() in resolved.parents
    except (OSError, RuntimeError) as exc:
        return None, f"its lock file `{rel}` could not be resolved ({os_reason(exc) if isinstance(exc, OSError) else 'a link loop'})", False
    if path.is_symlink() or not contained or not resolved.is_file():
        return None, f"its lock file `{rel}` is a link, or not a regular file inside the repository", False
    try:
        data = resolved.read_bytes()
    except OSError as exc:
        return None, f"its lock file `{rel}` could not be read ({os_reason(exc)})", False
    if hashlib.sha256(data).hexdigest() != digest:
        return None, (f"its lock file `{rel}` does not hash to the row's test-lock-sha256 "
                      "(rewritten, line endings included)"), False
    try:
        text = data.decode("utf-8")
    except UnicodeError:
        return None, f"its lock file `{rel}` is not UTF-8", False
    return _decode_payload(text), None, listed("--cached") is False

def _recorded_lock(vlog, sha_format=None, root=None):
    """Lock parsed from the first TDD-red row, a recovery lock, or a later relock."""
    first_date = None
    first_red = None
    later_red_locks = []
    kind_rows = []
    for line, m in _vlog_machine_rows(vlog, sha_format):
        if first_date is None:
            first_date = m.group("date")
        sha = _row_lock_sha(line)
        kind = sha.group(2) if sha else None
        if sha and kind:
            kind_rows.append((sha, line, kind))
        if m.group("exit") != "0":
            if first_red is None:
                first_red = line
                first_date = m.group("date")
            elif sha and not kind:
                later_red_locks.append(sha.group(1))
    if first_red is None:
        return first_date, None
    recovered = False
    kind = None
    if kind_rows:
        sha, lock_line, kind = kind_rows[-1]
    else:
        sha = _row_lock_sha(first_red)
        lock_line = first_red
        if not sha:
            # R3: the first red predates the lock writer. Take the first later
            # machine row that carries a trailing lock (any exit). Weaker than
            # first-red; later reds after that with a different sha still conflict.
            past = False
            for line, _m in _vlog_machine_rows(vlog, sha_format):
                if not past:
                    if line == first_red:
                        past = True
                    continue
                other = _row_lock_sha(line)
                if other:
                    sha = other
                    lock_line = line
                    recovered = True
                    break
            if not sha:
                return first_date, None
    parsed, problem, untracked = _lock_from_row(lock_line, sha.group(1), root) if sha else (None, None, False)
    # ADR-050: "done is refused … when a later red presents a different hash."
    # Kind rows are the done map (ADR-052), not a later-red conflict. A later
    # red with a different sha and no kind still conflicts.
    conflict = next((other for other in later_red_locks
                     if other != sha.group(1)), None)
    # BACKLOG §390, the owner 2026-10-20: a relock may move the check binding, and when it does, it is said. The first lock
    # a relock replaced is the first row carrying a lock with no kind: the first red's, or the recovery lock after it.
    first_check = None
    if kind:
        for line, _m in _vlog_machine_rows(vlog, sha_format):
            first = _row_lock_sha(line)
            if first and not first.group(2):
                # The first lock may be a sidecar too: through the one resolver (the cold review of ADR-129).
                first_map, _problem, _untracked = _lock_from_row(line, first.group(1), root)
                first_check = first_map.get("check") if first_map else None
                break
    return first_date, {
        "digest": sha.group(1),
        "map": parsed,
        "conflict": conflict,
        "recovered": recovered,
        "kind": kind,
        "first_check": first_check,
        "problem": problem,
        "untracked": untracked,
    }




class LockMove(str):
    """The advice line for a relock that moved the check binding, carrying the (from, to) pair and the
    text after the task label, so a caller can say one change once for every task it covers (BACKLOG §392).
    A str, so every caller that prints or counts advice is unchanged."""

    def __new__(cls, prefix, body, pair):
        move = super().__new__(cls, f"{prefix}{body}")
        move.pair, move.body = pair, body
        return move

def lock_findings(vlog, *, root, tests, label="", advise=True, only_file=None):
    """blocks and advice for a done claim against first-red hashes.

    `advise=False` is for a caller that discards the advice: it skips the second,
    hasher-2 reading of a hasher-1 lock, which doubled adr-next over a corpus
    (ADR-078; 7.7 s at 3.3.0, 15.7 s at 3.4.0, measured 2026-10-01).
    """
    prefix = f"{label}: " if label else ""
    # ADR-088 T1: the rows a lock is read from take the repository's sha width, as every row reader does.
    sha_format = object_format(root)
    date, recorded = _recorded_lock(vlog, sha_format, root=root)
    if recorded is None:
        missing = (
            f"{prefix}marked done but has no first-red test-lock-sha256 — "
            "UNPROVEN, not a skip of the lock; frozen at the first red — run "
            "adr-verify again so a later row can carry a recovery lock "
            "(weaker than first-red)"
        )
        # A later green attaches a recovery lock only when the log already holds a
        # red row (lock_suffix_for_run). With none, "run adr-verify again" appends
        # another lockless green for ever — the loop a real corpus hit (§274).
        if not any(m.group("exit") != "0" for _line, m in _vlog_machine_rows(vlog, sha_format)):
            missing = (
                f"{prefix}marked done but has no first-red test-lock-sha256 — "
                "UNPROVEN, not a skip of the lock; the log holds no red row and a "
                "green never locks, so a red run is required: set the "
                "implementation aside (never the tests), run adr-verify for the "
                "red, restore it, then run adr-verify for the green"
            )
        if date is None or date < TEST_HASH_REQUIRED_FROM:
            # Keyed on the ENTRY's date, not today's: "(advisory until <date>)" read as a
            # grace period that had ended (a Windows chaos round of 916b515).
            when = "an undated entry" if date is None else f"an entry recorded before {TEST_HASH_REQUIRED_FROM}"
            return [], [missing + f" (advisory: {when})"]
        return [missing + f" (required from {TEST_HASH_REQUIRED_FROM})"], []

    if recorded.get("conflict"):
        return [f"{prefix}a later red row carries a different first-red "
                f"test-lock-sha256 ({recorded['conflict'][:12]}… vs "
                f"{recorded['digest'][:12]}…) — done is refused"], []

    if recorded["map"] is None:
        why = f": {recorded['problem']}" if recorded.get("problem") else ""
        return [f"{prefix}first-red test-lock-sha256 is present but the lock map "
                f"could not be read{why} — UNPROVEN"], []
    hasher = recorded["map"].get("hasher", 1)
    if hasher not in LOCK_HASHERS:
        return [f"{prefix}the lock map was taken by hasher {hasher}, which this reader "
                "does not know — UNPROVEN; no body is compared under another hasher"], []
    # Compared under the reading that took it, so no recorded lock changes meaning
    # because the reader changed (ADR-078 F-1).
    tests = [(name, rel.replace("\\", "/")) for name, rel in tests]
    if only_file is not None:
        # Group by the recorded spelling for display, but select by file identity.
        # Resolve a missing file's parent too, so a deletion still finds a dotted path.
        changed = only_file.replace("\\", "/")
        def matches(rel):
            rel = rel.replace("\\", "/")
            if rel == changed or _same_file(root, rel, changed):
                return True
            if root is None:
                return False
            try:
                return (Path(root) / rel).resolve() == (Path(root) / changed).resolve()
            except (OSError, RuntimeError):
                return False
        recorded_bodies = recorded["map"]["bodies"]
        paths = {rel for rel, _ in recorded_bodies}
        paths.update(rel for _, rel in tests)
        matching = {rel for rel in paths if matches(rel)}
        bodies = {key: digest for key, digest in recorded_bodies.items() if key[0] in matching}
        if not bodies:
            return [], []
        tests = [(name, rel) for name, rel in tests if rel in matching]
        snapshot = snapshot_lock(root, tests, hasher=hasher)
        return _locked_body_findings(root, prefix, hasher, bodies, snapshot), []
    current = snapshot_lock(root, tests, hasher=hasher)
    recorded_map = recorded["map"]
    blocks = []
    advice = []
    if recorded.get("untracked"):
        advice.append(f"{prefix}its lock file is not committed yet: commit it with the row, or a clone cannot read this "
                      "lock (ADR-129)")
    if advise and any(Path(rel).suffix.lower() in _H2_JS_SUFFIXES for _n, rel in tests):
        newer = snapshot_lock(root, tests)
        if newer["hasher"] > hasher and (newer["bodies"], newer["unproven"]) != (current["bodies"], current["unproven"]):
            advice.append(
                f"{prefix}this lock was taken by hasher {hasher}, and hasher {newer['hasher']} reads its "
                f"JavaScript test files differently ({'ADR-078' if newer['hasher'] == 2 else 'ADR-083'}) — "
                f"`adr-verify --relock` takes a hasher-{newer['hasher']} lock once nothing has moved")
    if recorded.get("kind"):
        cmd = ("adr-verify --relock --replace-hashes"
               if recorded["kind"] == "replace" else "adr-verify --relock")
        advice.append(
            f"{prefix}lock map was taken by `{cmd}` — weaker than first-red")
        moved_from, moved_to = recorded.get("first_check"), (recorded["map"] or {}).get("check")
        if moved_from is not None and moved_from != moved_to:
            def said(check):
                return ("no declared check" if check == "absent" else "a check that could not be read"
                        if check in (None, "unproven") else f"the check with sha256 {check[:12]}…")
            advice.append(LockMove(
                prefix,
                f"the relock moved the check binding from {said(moved_from)} to {said(moved_to)}: "
                "done rests on the relock, not on a red under the declared check (BACKLOG §390)",
                (moved_from, moved_to)))
    elif recorded.get("recovered"):
        advice.append(
            f"{prefix}first-red lock is recovered from a later row, not the "
            "first TDD-red — weaker than first-red evidence")
    rec_check = recorded_map.get("check")
    cur_check = current["check"]
    if rec_check == "unproven" or cur_check == "unproven":
        blocks.append(f"{prefix}.quality-harness.json check could not be read — UNPROVEN")
    elif rec_check == "absent" and cur_check is not None:
        blocks.append(f"{prefix}.quality-harness.json check was absent at first-red "
                      "and is now declared — done is refused")
    elif rec_check not in (None, "absent", "unproven") and cur_check is None:
        blocks.append(f"{prefix}.quality-harness.json check was locked and is now "
                      "absent — done is refused")
    elif rec_check not in (None, "absent", "unproven") and cur_check is not None:
        cur_hex = hashlib.sha256(cur_check.encode("utf-8")).hexdigest()
        if rec_check != cur_hex:
            blocks.append(f"{prefix}.quality-harness.json check string moved — done is refused")
    recorded_bodies = recorded_map.get("bodies") or {}
    recorded_unproven = recorded_map.get("unproven") or set()
    # R2: empty bodies + unproven is a pre-hasher artifact only for names the
    # hasher can now see. Still-unhashable names stay UNPROVEN (ADR-005: a
    # truncated regex / helper / ghost is not "the tool could not see the language").
    tool_blind = not recorded_bodies and recorded_unproven
    # Sorted: a set's order follows the process's hash seed, and the advice order changed between identical runs (an outside
    # run of v3.8.64 on Windows, BACKLOG §450).
    for key in sorted(recorded_unproven):
        rel, name = key
        if tool_blind and (rel, name) in current["bodies"]:
            advice.append(
                f"{prefix}Tests-table `{rel}`::{name} could not be hashed at "
                "first red — UNPROVEN; the lock hashed no bodies, so this is "
                "not evidence of tampering")
        else:
            blocks.append(
                f"{prefix}Tests-table `{rel}`::{name} could not be hashed — "
                "UNPROVEN, done is refused; frozen at the first red")
    blocks.extend(_locked_body_findings(root, prefix, hasher, recorded_bodies, current))
    return blocks, advice


def _locked_body_findings(root, prefix, hasher, recorded_bodies, current):
    blocks = []
    for (rel, name), digest in recorded_bodies.items():
        now = current["bodies"].get((rel, name))
        if now is None:
            # The same file spelled another way in today's Tests row — an 8.3 name on Windows, a
            # link, a case variant — is not a vanished test: compare its digest (BACKLOG §350 C8).
            now = next((d for (r, n), d in current["bodies"].items()
                        if n == name and r != rel and _same_file(root, r, rel)), None)
        if now is None and rel in current.get("unreadable", ()):
            blocks.append(f"{prefix}locked test `{rel}`::{name} could not be read — the file is there, "
                          "but not as UTF-8 text, or not openable by this process — UNPROVEN, done is refused")
        elif now is None:
            blocks.append(f"{prefix}locked test `{rel}`::{name} vanished — done is refused")
        elif now != digest:
            # A lock taken before regex literals were masked could stop at a `}`
            # or a quote inside one and hash only a PREFIX of the test. If the old
            # extraction still reproduces the recorded digest, that prefix is
            # unchanged and the rest of the body was never locked — which is not
            # "hash moved" (that reads as tampering) and not "unchanged" either
            # (an edit after the prefix is invisible to such a lock). UNPROVEN.
            # Checked FIRST: the §212 extraction also read an options object as the
            # body, so for such a test both reproduce the digest, and only this one
            # names why. A test with no options object cannot match here — its
            # options-as-body digest IS the current one, which already differs.
            if hasher == 1 and _legacy_digest(root, rel, name, options_as_body=True) == digest:
                # The same class as §212 and the same answer: the lock hashed the
                # options object before the callback, so it never covered the test
                # and an edit to the test was invisible to it (BACKLOG §305).
                blocks.append(
                    f"{prefix}locked test `{rel}`::{name} was locked over its options "
                    "object (`test(name, {…}, fn)`), never its body (BACKLOG §305): an edit "
                    "to the test was invisible to that lock — UNPROVEN, done is refused "
                    "until `adr-verify --relock --replace-hashes` locks the body")
            elif hasher == 1 and _legacy_digest(root, rel, name, before_regex_masking=True) == digest:
                blocks.append(
                    f"{prefix}locked test `{rel}`::{name} was locked before regex literals "
                    "were masked, over a span that stopped inside one (BACKLOG §212): that "
                    "span is unchanged and the rest of the body was never locked — UNPROVEN, "
                    "done is refused until `adr-verify --relock --replace-hashes` locks the "
                    "whole body")
            else:
                # The way out is named, and gated on review: work-next named bare
                # `adr-verify`, which this same lock refuses again (BACKLOG §281 item 7).
                blocks.append(f"{prefix}locked test `{rel}`::{name} hash moved — done is refused; "
                              "once the change to the test is reviewed, "
                              "`adr-verify --relock --replace-hashes` re-locks it")
    return blocks


def lock_blocks_done(text, root):
    """True when is_done must withhold done because the lock does not hold."""
    log = sections_of(text).get("Verification Log", [])
    blocks, _advice = lock_findings(
        log, root=root, tests=tests_table_rows(text), label="", advise=False)
    return bool(blocks)
