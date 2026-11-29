"""Select the live task files changed on a PR and identify each command before CI runs it."""
import json
import os
import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "plugin" / "lib"))
import record  # noqa: E402

WORKFLOW = ".github/workflows/task-acceptance.yml"
SCRIPT = "scripts/pr-acceptance.py"
SMOKE = "docs/adr/ADR-146-a-pin-landing-is-not-re-mutated/tasks/T1-landing-class.md"


def select_tasks(base, summary):
    head = subprocess.check_output(["git", "rev-parse", "HEAD"], text=True, timeout=10).strip()
    changed = subprocess.check_output([
        "git", "diff", "--no-renames", "--diff-filter=AMT", "--name-only", "-z",
        f"{base}...{head}", "--", ":(glob)docs/adr/**/tasks/*.md", WORKFLOW, SCRIPT,
    ], timeout=30)
    paths = set(changed.decode("utf-8").split("\0")) - {""}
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
        if task.is_symlink() or not task.is_file():
            raise ValueError(f"{path!r} is not a regular task file")
        sections = record.sections_of(task.read_text(encoding="utf-8"))
        fence = record.acceptance_fence(sections.get("Acceptance", []))
        if fence is None or not record.normalize_acceptance(fence):
            print("    UNRUN: no runnable Acceptance fence.\n", file=summary)
            continue
        command = record.normalize_acceptance(fence)
        digest = record.acceptance_digest(command)
        print(f"    acceptance-sha256: {digest}", file=summary)
        for line in command.split("\n"):
            print(f"    {line}", file=summary)
        print(file=summary)
        selected.append(path)
    print(f"Runnable tasks selected: {len(selected)}. Each replay job reports its own result.", file=summary)
    return selected


if __name__ == "__main__":
    with open(os.environ["GITHUB_STEP_SUMMARY"], "a", encoding="utf-8") as report:
        tasks = select_tasks(sys.argv[1], report)
    print("tasks=" + json.dumps(tasks, ensure_ascii=True))
