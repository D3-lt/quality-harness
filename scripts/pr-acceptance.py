"""Select the live task files changed on a PR and identify each command before CI runs it."""
import json
import os
import runpy
import subprocess
import sys
from pathlib import Path

VERIFY_PATH = Path(__file__).resolve().parents[1] / "plugin/bin/adr-verify"
verifier = runpy.run_path(str(VERIFY_PATH))

WORKFLOW = ".github/workflows/task-acceptance.yml"
SCRIPT = "scripts/pr-acceptance.py"
SMOKE = "docs/adr/ADR-146-a-pin-landing-is-not-re-mutated/tasks/T1-landing-class.md"


def read_blob(head, path):
    entry = subprocess.check_output(
        ["git", "--literal-pathspecs", "ls-tree", "-z", head, "--", path], timeout=10,
    )
    # Only regular blobs are tasks. Do not resolve symlinks on the host.
    metadata = entry.partition(b"\t")[0].split()
    if not metadata or metadata[0] not in {b"100644", b"100755"}:
        raise ValueError("not a regular task file")
    return subprocess.check_output(["git", "cat-file", "blob", metadata[2].decode("ascii")], timeout=10)


def select_tasks(base, head, summary):
    changed = subprocess.check_output([
        "git", "diff", "--no-renames", "--diff-filter=AMT", "--name-only", "-z",
        f"{base}...{head}", "--", ":(glob)docs/adr/**/tasks/*.md", WORKFLOW, SCRIPT,
    ], timeout=30)
    paths = set(os.fsdecode(changed).split("\0")) - {""}
    # Exercise the workflow itself on a real, runnable task when the replay machinery changes.
    smoke = WORKFLOW in paths or SCRIPT in paths
    paths.difference_update({WORKFLOW, SCRIPT})
    if smoke:
        paths.add(SMOKE)
    selected = []
    print(f"### Task Acceptance at `{head}`\n", file=summary)
    for path in sorted(paths):
        task = Path(path)
        if task.name.casefold() == "readme.md":
            continue
        label = "workflow check" if smoke and path == SMOKE else "changed task"
        print(f"    {label}: {json.dumps(path)}", file=summary)
        try:
            path.encode("utf-8")
        except UnicodeEncodeError:
            print("    UNRUN: path is not UTF-8.\n", file=summary)
            continue
        try:
            fence = verifier["acceptance_of"](read_blob(head, path).decode("utf-8"))
        except UnicodeDecodeError:
            print("    UNRUN: task is not UTF-8.\n", file=summary)
            continue
        except (ValueError, subprocess.SubprocessError) as error:
            reason = str(error) if isinstance(error, ValueError) else "Git could not read this task"
            print(f"    UNRUN: {reason}.\n", file=summary)
            continue
        if verifier["runs_nothing"](fence):
            print("    UNRUN: no runnable Acceptance fence.\n", file=summary)
            continue
        command = verifier["normalize_acceptance"](fence)
        digest = verifier["acceptance_digest"](command)
        print(f"    acceptance-sha256: {digest}", file=summary)
        for line in command.split("\n"):
            print(f"    {line}", file=summary)
        print(file=summary)
        if len(selected) == 256:
            print("    UNRUN: Actions matrix limit reached.\n", file=summary)
            continue
        selected.append({"path": path, "digest": digest})
    print(f"Runnable tasks selected: {len(selected)}. Each replay job reports its own result.", file=summary)
    return selected


if __name__ == "__main__":
    if sys.argv[1] == "--replay":
        path, expected = sys.argv[2:]
        fence = verifier["acceptance_of"](Path(path).read_text(encoding="utf-8"))
        if fence is None or verifier["acceptance_digest"](verifier["normalize_acceptance"](fence)) != expected:
            sys.exit("UNRUN: checked-out Acceptance differs from the selected command")
        sys.exit(subprocess.call([sys.executable, "-I", str(VERIFY_PATH), path]))
    with open(os.environ["GITHUB_STEP_SUMMARY"], "a", encoding="utf-8") as report:
        tasks = select_tasks(sys.argv[1], sys.argv[2], report)
    print("tasks=" + json.dumps(tasks, ensure_ascii=True))
