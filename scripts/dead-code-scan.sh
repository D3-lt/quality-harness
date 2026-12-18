#!/usr/bin/env bash
# dead-code-scan.sh — the pre-release dead-code scan (CLAUDE.md §13), with local tools.
#
# Four scanners, each reporting its version, its command and its count:
#   1. scripts/orphan-sweep.mjs — this repository's own: a definition in plugin/ that
#      nothing shipped reaches.
#   2. vulture, for the Python (plugin/bin, plugin/lib, scripts, tests), run through
#      `uvx` so nothing is installed into a system Python. Deliberate names are in
#      scripts/vulture-allowlist.py, each with its reason.
#   3. knip, for the JavaScript, run through `npx` on a scratch copy of the tracked
#      tree: the repository ships no package.json, and knip needs one. Exports used
#      inside their own file are not findings (`ignoreExportsUsedInFile`): orphan-sweep
#      already proves those are reached. It runs twice: once with the tests as entry
#      points, for dead code anywhere, and once `--production`, without them, where an
#      export only a test reaches is a finding (four were, 2026-09-28). The workflow
#      scripts (`plugin/workflows/*.js`) are scanned too; their `meta` is read by the
#      Workflow host rather than imported, so knip's export check is off there and any
#      other export is named here instead.
#   4. scripts/unused-names.sh: an import or a local nothing in its own file reads, which
#      none of the three above can see (ruff and biome, pinned). The gate runs it too.
#
# Not scanned: the shell scripts. No standard dead-code tool reads bash; say so rather
# than count them as clean.
#
# A tool that is not available is said, with how to get it, and the scan is UNPROVEN
# rather than clean (exit 3). Exit 0: every tool ran and found nothing. Exit 1: a
# finding. Nothing here edits the tree.
set -u
here=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$here" || exit 2
findings=0
unrun=0

echo "== orphan-sweep (this repository's own)"
node scripts/orphan-sweep.mjs || findings=1

echo "== vulture (Python)"
if command -v uvx >/dev/null 2>&1; then
  files=()
  while IFS= read -r f; do
    case "$f" in
      tests/fixtures/*) continue ;;
      *.py) files+=("$f") ;;
      *) head -1 "$f" | grep -q python && files+=("$f") ;;
    esac
  done < <(git ls-files --cached --others --exclude-standard 'plugin/bin/*' 'plugin/lib/*.py' 'scripts/*.py' 'tests/*.py' | grep -vxF scripts/vulture-allowlist.py)
  # An empty list is not read, which is not clean (ADR-005); and bash before 4.4 calls an empty array unbound under
  # `set -u`, which ended the whole scan here (BACKLOG §381 item 20). The guard is unused-names.sh's.
  if [ "${#files[@]}" -gt 0 ]; then
    echo "vulture $(uvx vulture --version 2>/dev/null | awk '{print $2}') over ${#files[@]} file(s), --min-confidence 60"
    uvx vulture --min-confidence 60 "${files[@]}" scripts/vulture-allowlist.py || findings=1
  else
    echo "UNRUN: vulture had no Python file to read."
    unrun=1
  fi
else
  echo "UNRUN: vulture needs uvx (brew install uv) or pipx (brew install pipx; pipx run vulture)."
  unrun=1
fi

echo "== knip (JavaScript)"
if command -v npx >/dev/null 2>&1; then
  scratch=$(mktemp -d "${TMPDIR:-/tmp}/qh-knip.XXXXXX")
  trap 'rm -rf "$scratch"' EXIT
  # Copy the listed working tree directly: an addition already staged is neither modified
  # relative to the index nor untracked, and a staged deletion must not survive from HEAD.
  git ls-files -z --cached --others --exclude-standard | while IFS= read -r -d '' f; do
    [ -f "$f" ] || [ -L "$f" ] || continue
    printf '%s\0' "$f"
  done | tar --null -T - -cf - | tar -xf - -C "$scratch"
  printf '%s\n' '{ "name": "qh-dead-code-scan", "private": true, "type": "module" }' > "$scratch/package.json"
  # ignoreBinaries: OS tools a test spawns, never npm packages — mkfifo (chaos-315-fifo), perl
  # (chaos-315-mutate-catalogue bounds a child's lifetime with it), go (qh-core-parity builds the Go
  # core, ADR-110), gofmt (go-format asserts the Go core is gofmt-clean, BACKLOG §413) and jq
  # (post-edit-check's jq-dependent tests ask for it by name to skip where it is absent, ADR-119 T4).
  # knip reads an unlisted binary as a missing dependency; the repository has no package.json to list
  # them in.
  # Frozen, retired Node-hook callbacks still spell these removed imports. Active cases run in selftest;
  # only their unresolved-import diagnostics are exempt, never production imports or other findings.
  # Include nested helpers in the scan. Only count-spawns loads via node --import
  # (work-next-batch.test.mjs), so knip cannot follow a static import to it.
  printf '%s\n' '{
  "entry": ["scripts/*.mjs!", "plugin/scripts/*.mjs!", "plugin/workflows/*.js!", "tests/*.test.mjs", "tests/*.mjs", "tests/helpers/count-spawns.mjs"],
  "project": ["scripts/**/*.mjs!", "plugin/**/*.mjs!", "plugin/workflows/*.js!", "tests/*.mjs", "tests/helpers/**/*.mjs"],
  "ignoreExportsUsedInFile": true,
  "ignoreBinaries": ["mkfifo", "perl", "go", "gofmt", "jq"],
  "ignoreDependencies": ["internal"],
  "ignoreIssues": {
    "plugin/workflows/*.js": ["exports"],
    "tests/gate-rules.test.mjs": ["unresolved"],
    "tests/publish-hook.test.mjs": ["unresolved"]
  }
}' > "$scratch/knip.json"
  echo "knip $(cd "$scratch" && npx -y knip@6 --version 2>/dev/null | tail -1), --include-entry-exports, then --production"
  (cd "$scratch" && npx -y knip@6 --no-progress --include-entry-exports) || findings=1
  (cd "$scratch" && npx -y knip@6 --no-progress --include-entry-exports --production) || findings=1
  for workflow in "$scratch"/plugin/workflows/*.js; do
    other=$(grep -nE '^export ' "$workflow" | grep -v '^1:export const meta = ' || true)
    if [ -n "$other" ]; then
      echo "plugin/workflows/$(basename "$workflow") exports more than meta, which knip does not check there: $other"
      findings=1
    fi
  done
else
  echo "UNRUN: knip needs npx (Node.js)."
  unrun=1
fi

echo "== unused names, per file (ruff and biome)"
bash scripts/unused-names.sh .
case $? in 0) ;; 3) unrun=1 ;; *) findings=1 ;; esac

if [ "$findings" -ne 0 ]; then echo "dead-code-scan: findings above"; exit 1; fi
if [ "$unrun" -ne 0 ]; then echo "dead-code-scan: UNPROVEN — a scanner could not run"; exit 3; fi
echo "dead-code-scan: every scanner ran and found nothing"
