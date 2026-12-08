#!/usr/bin/env python3
"""test-locks — which ADR tasks lock the tests in a file, before you edit one.

A task's Verification Log records a test lock: a hash of the body of every test its
Tests table names, with the names base64-encoded (`test-lock-b64:`), so `git grep
"<test name>" docs/adr` finds nothing. Editing a locked test's body refuses that
task's `done` and fails the gate (corpus-lint). It happened three times before this
existed: 2026-09-25, 2026-09-26, and 2026-09-28, when ADR-068 T2 locked "reported: the
nag says what changed in a form a person can read" (BACKLOG §314). Run it first:

    python3 scripts/test-locks.py tests/lifecycle.test.mjs [name-substring] [--files] [--root DIR]

It prints each locked test once with the tasks that lock it, by record and task id
(`<test name> ← ADR-060 T1, T2; ADR-105 T1`), and then a count; `--files` prints the
old form, one `<task file>: <test name>` line per lock. A locked test stays
byte-identical: add a new test beside it, or change a helper it calls.
Exit 0: the corpus was read (a report, never a gate). Exit 2: git could not list the
task files, or a listed task file could not be read (each is named after the report),
which is could-not-look, never "nothing is locked". A task under a fixture or generated
directory (record.UNINTERESTING_DIRECTORY: `fixtures`, `golden`, ...) is not one of the
repository's, so it is not read: a negative golden fixture there is broken on purpose. The
report says how many were skipped and names the first few, so a real task there is not
dropped unseen.
REPOSITORY TOOLING.
"""
import re
import subprocess
import sys
from pathlib import Path
# A Windows console is cp1252, and the grouped lines print `←`: the print raised UnicodeEncodeError there (a Windows peer's
# selftest at ba0b93e6). As every gate in plugin/bin does, standard output and error are UTF-8 whatever the console says.
for _s in (sys.stdout, sys.stderr):
    try:
        _s.reconfigure(encoding="utf-8", errors="replace")
    except Exception:
        pass

HERE = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(HERE / "plugin" / "lib"))
import record  # noqa: E402


def locks(target, needle=None, root=HERE):
    """([(task file, test name)] whose recorded lock names a test in `target`, [(task file, why it could not
    be read)], [task files skipped under a fixture or generated directory]), or None when git could not list
    the task files."""
    listing = subprocess.run(
        ["git", "-C", str(root), "ls-files", "--cached", "--others", "--exclude-standard", "--", "*/tasks/*.md"],
        capture_output=True, text=True, timeout=30)
    if listing.returncode != 0:
        return None
    found, unread, skipped = [], [], []
    for rel in listing.stdout.splitlines():
        if record.under_uninteresting_directory(rel):
            skipped.append(rel)
            continue
        try:
            text = record.read_regular(Path(root) / rel)
        except OSError as exc:
            unread.append((rel, record.os_reason(exc)))
            continue
        _date, lock = record._recorded_lock(record.sections_of(text).get("Verification Log", []), root=str(root))
        if not lock or not lock["map"]:
            continue
        for test_file, name in sorted(lock["map"]["bodies"]):
            if test_file == target and (needle is None or needle in name):
                found.append((rel, name))
    return found, unread, skipped



def task_label(rel):
    """`ADR-060`, `T1` for a task file under docs/adr, else the path and no id."""
    match = re.search(r"(ADR-\d+)[^/]*/tasks/(T\d+)-", rel)
    return (match.group(1), match.group(2)) if match else (rel, "")


def grouped(found):
    """One line per locked test, naming its tasks by record (the owner, 2026-10-27: 288 lines for one file)."""
    by_test = {}
    for task, name in found:
        by_test.setdefault(name, []).append(task_label(task))
    lines = []
    for name, labels in by_test.items():
        records = {}
        for adr, tid in labels:
            records.setdefault(adr, []).append(tid)
        named = "; ".join(f"{adr} {', '.join(sorted(filter(None, tids), key=lambda t: int(t[1:])))}".rstrip()
                          for adr, tids in records.items())
        lines.append(f"{name} ← {named}")
    return lines

def main(argv):
    root = HERE
    if "--root" in argv:
        at = argv.index("--root")
        root = Path(argv[at + 1])
        argv = argv[:at] + argv[at + 2:]
    files = "--files" in argv
    argv = [arg for arg in argv if arg != "--files"]
    if not argv:
        print(__doc__)
        return 2
    target = argv[0].replace("\\", "/")
    looked = locks(target, argv[1] if len(argv) > 1 else None, root)
    if looked is None:
        print("test-locks: UNPROVEN — git could not list the task files, so whether anything is locked is unknown")
        return 2
    found, unread, skipped = looked
    for line in ([f"{task}: {name}" for task, name in found] if files else grouped(found)):
        print(line)
    print(f"{len(found)} lock(s) on {target}")
    if skipped:
        shown = ", ".join(skipped[:3]) + (", ..." if len(skipped) > 3 else "")
        print(f"test-locks: {len(skipped)} path(s) skipped under fixture or generated directories: {shown}")
    for task, why in unread:
        print(f"test-locks: could not read {task} — {why}")
    if unread:
        print(f"test-locks: PARTIAL — {len(unread)} task file(s) could not be read, so a lock they hold is unknown")
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
