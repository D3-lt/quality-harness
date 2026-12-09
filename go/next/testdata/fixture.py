# Writes a small corpus, runs plugin/bin/adr-next (Python) over it, prints the files and the answers as JSON for
# go/next/next_test.go. Paths in the answers are rewritten from the real root to /fx.
import json, os, subprocess, sys, tempfile
gate = sys.argv[1]
files = {
    "docs/adr/ADR-001-demo.md": "# ADR-001: demo\n\n**Status:** Accepted\n\n## Context\n\nx\n\n## Decision\n\ny\n",
    "docs/adr/ADR-001-demo/tasks/T1-first.md": "# Task ADR-001-T1: first step\n\n**Depends-on:** none\n\n## Acceptance\n\n```bash\nset -e\nnpm test\n```\n\n## Verification Log\n",
    "docs/adr/ADR-001-demo/tasks/T2-second.md": "# Task ADR-001-T2: second <step>\n\n**Depends-on:** T1, ADR-009-T4\n\n## Acceptance\n\n```bash\nmake check\n```\n",
    "docs/adr/ADR-001-demo/tasks/T3-stop.md": "# Task ADR-001-T3: signed stop\n\n## Acceptance\n\nAcceptance is human-observed: a person looks.\n\n## Verification Log\n\n- 2026-01-02 · human-observed · decision BLOCKED — neither ship nor withdraw\n",
    "docs/adr/ADR-001-demo/tasks/T4-gone.md": "# Task ADR-001-T4: café ✓ \U0001F600 \"q\"\n\n**Status:** Withdrawn 2026-01-01. Not built.\n\n## Acceptance\n\n```bash\ntrue\n```\n",
    "docs/adr/ADR-001-demo/tasks/T5-wait.md": "# Task ADR-001-T5: outside\n\n**Blocked-on:** the vendor\n\n## Acceptance\n\n```bash\ntrue\n```\n",
    "docs/adr/ADR-001-demo/tasks/notes.md": "# Task ADR-007-T6: copied\n\n## Acceptance\n\n```bash\ntrue\n```\n",
}
root = tempfile.mkdtemp(dir=sys.argv[2])
for rel, text in files.items():
    p = os.path.join(root, rel)
    os.makedirs(os.path.dirname(p), exist_ok=True)
    with open(p, "w", encoding="utf-8", newline="") as f:
        f.write(text)
cases = []
for args in (["docs/adr/ADR-001-demo/tasks"], ["docs/adr/ADR-001-demo/tasks", "--json"], ["docs/adr/ADR-001-demo", "--all"],
             ["docs/adr", "--json"], ["docs/adr"], ["docs/adr/ADR-001-demo.md", "--all"]):
    full = [os.path.join(root, args[0])] + args[1:]
    r = subprocess.run([sys.executable, gate] + full, capture_output=True, text=True, env={**os.environ, "QH_ADR_NEXT": "py"})
    cases.append({"args": ["/fx/" + args[0]] + args[1:], "stdout": r.stdout.replace(root, "/fx"),
                  "stderr": r.stderr.replace(root, "/fx"), "code": r.returncode})
json.dump({"files": {"/fx/" + k: v for k, v in files.items()}, "cases": cases}, sys.stdout, indent=1, ensure_ascii=False)
