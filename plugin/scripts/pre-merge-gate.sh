#!/bin/sh
# The pre-merge gate (docs/port/proposal.md §3, §7, §8.1): the ONE place the artifact pass, the lock drift scan and the
# full project check run. The landing step calls it once, on the stacked tip, never a hook and never per commit.
#
#   pre-merge-gate.sh <repo> <tip-ref> [<base-ref>]
#
# base-ref defaults to the merge base of the tip and `main`. It checks out the tip in a detached scratch worktree (the
# repository's own tree is not changed), then runs:
#   1. the artifact pass over every path the stack added, changed, deleted or renamed away from (a rename is its source
#      deleted and its target added): facts-gate-dispatch.sh --batch, which also scans lock drift for each changed non-md
#      file (one pass, existing gates, no new engine). Its history lookups read the tip, then the base, so a deleted record
#      is judged against the catalog the base held, even when that catalog moved or is gone at the tip;
#      then report advisory syntax diagnostics for changed regular files that have a supported parser;
#   2. the project's full check at the tip, once per sha: when the repository's own checkout IS the tip (HEAD at it, nothing
#      changed or untracked), qh-check runs there without --again, so a pass already recorded for that tree (a release's own
#      full check right before it lands) is reused and says "already passed", and a miss runs it once and records it; any
#      other tip runs qh-check.mjs --again in the scratch worktree.
# One verdict line on stdout (check=ok(reused) when the full check was a recorded pass, not a run); the findings of the gates go to stderr. Exit 0 GREEN, 1 RED, 2 usage or could not run.
# Bounds without a `timeout` binary, which hosted macOS lacks (exit 127 there): the artifact batch stops at the deadline its
# request carries, and qh-check stops its check's process tree at QUALITY_HARNESS_CHECK_TIMEOUT seconds (1800 unless set).
set -u
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
usage() { echo 'usage: pre-merge-gate.sh <repo> <tip-ref> [<base-ref>]' >&2; exit 2; }
[ $# -ge 2 ] && [ $# -le 3 ] || usage
repo=$1 tip=$2 base=${3-}
git -C "$repo" rev-parse --git-dir >/dev/null 2>&1 || { echo "pre-merge-gate: UNRUN $repo is not a git repository"; exit 2; }
tipsha=$(git -C "$repo" rev-parse --verify --quiet "$tip^{commit}") || { echo "pre-merge-gate: UNRUN unknown tip $tip"; exit 2; }
if [ -z "$base" ]; then
  base=$(git -C "$repo" merge-base "$tipsha" main 2>/dev/null) || { echo "pre-merge-gate: UNRUN no base given and no merge base with main"; exit 2; }
fi
basesha=$(git -C "$repo" rev-parse --verify --quiet "$base^{commit}") || { echo "pre-merge-gate: UNRUN unknown base $base"; exit 2; }

scratch=$(mktemp -d "${TMPDIR:-/tmp}/qh-gate-XXXXXX") || exit 2
tree=$scratch/tree
cleanup() { git -C "$repo" worktree remove --force "$tree" >/dev/null 2>&1; rm -rf "$scratch"; }
trap cleanup EXIT
git -C "$repo" worktree add --detach "$tree" "$tipsha" >/dev/null 2>&1 || { echo "pre-merge-gate: UNRUN could not check out $tipsha"; exit 2; }

# 1. artifact pass + lock drift, once. The request is the batch contract of run-shell-hook.mjs. No delete filter and no rename
# detection: a path that exists only at the base is judged too, or a landing that deletes a catalogued record passes with files=0.
git -C "$tree" diff --raw -z --no-renames --no-abbrev "$basesha" "$tipsha" >"$scratch/files" || { echo "pre-merge-gate: UNRUN could not list the changed paths"; exit 2; }
request=$(node -e '
const fs = require("fs"), path = require("path")
const [tree, list, count] = process.argv.slice(1)
const entries = fs.readFileSync(list, "utf8").split("\0")
const paths = [], syntaxPaths = [], readmes = new Map()
const removed = new Map(), added = new Map()
// Without rename detection each raw entry is a header followed by one path. Only parse regular files present at the tip.
for (let i = 0; i + 1 < entries.length; i += 2) {
  const file = path.join(tree, entries[i + 1])
  paths.push(file)
  const [before, after, oldID, newID, status] = entries[i].slice(1).split(" ")
  if (status === "D" && before === "100644") removed.set(file, oldID)
  if (status === "A" && after === "100644") added.set(file, newID)
  if (after !== "100644" && after !== "100755") continue
  if (path.basename(file) === "README.md") readmes.set(path.dirname(file), newID)
  if (/\.(?:mjs|cjs|sh|bash|json|py|php)$/.test(file)) syntaxPaths.push(file)
}
fs.writeFileSync(count, String(paths.length))

// Retirement moves a record and its tasks into a sibling archive. Prove the
// source with the full Git blob IDs. The new catalog and every destination
// still go through adr-retire-check, which verifies the seal and receipts.
const units = new Map(), archives = new Set(), oldIDs = new Set(removed.values())
for (const [file, id] of added) {
  if (oldIDs.has(id) && /^ADR-\d+-.*\.md$/.test(path.basename(file))) archives.add(path.dirname(file))
}
for (const archive of archives) {
  const blob = readmes.get(archive)
  if (!blob) continue
  // Git can check out an LF marker as CRLF. Read the same committed
  // bytes as archiveHistory once per candidate archive, never per task.
  const options = { encoding: "utf8", windowsHide: true, timeout: 5000, maxBuffer: 4 * 1024 * 1024 }
  const catalog = require("node:child_process").execFileSync("git", ["-C", tree, "cat-file", "blob", blob], options)
  const lines = catalog.split("\n")
  if (!lines.includes("**Lifecycle:** Frozen historical ADR records")) continue
  const roots = lines.filter(line => line.startsWith("**Active corpus:**"))
  const sibling = roots.length === 1 && /^\*\*Active corpus:\*\* \.\.\/([\w-]+)$/.exec(roots[0])
  if (!sibling) continue
  const active = path.join(path.dirname(archive), sibling[1])
  for (const line of lines) {
    const row = /^\| \[(ADR-\d+)\]\((\1-[\w.-]+)\.md\) \|/.exec(line)
    if (!row) continue
    const stem = path.join(active, row[2])
    const target = path.join(archive, row[2])
    const id = removed.get(stem + ".md")
    if (!id || id !== added.get(target + ".md") || fs.lstatSync(stem, { throwIfNoEntry: false })) continue
    units.set(stem, { target, sources: [stem + ".md"] })
  }
}
for (const [file, id] of removed) {
  const tasks = path.dirname(file)
  if (path.basename(tasks) !== "tasks" || !file.endsWith(".md")) continue
  const stem = path.dirname(tasks)
  const unit = units.get(stem)
  if (!unit) continue
  if (added.get(path.join(unit.target, "tasks", path.basename(file))) === id) unit.sources.push(file)
  else units.delete(stem)
}
const paired = new Set([...units.values()].flatMap(unit => unit.sources))
process.stdout.write(JSON.stringify({ paths: paths.filter(file => !paired.has(file)), syntaxPaths, deadline: Date.now() + 300000, windowMs: 300000, timeoutMs: 30000, cwd: tree }))
' "$tree" "$scratch/files" "$scratch/count") || { echo "pre-merge-gate: UNRUN could not build the artifact request (node)"; exit 2; }
files=$(cat "$scratch/count") || exit 2
artifact=ok
if [ "$files" -gt 0 ]; then
  # The batch owns the verdict. Its stdout also contains informational messages about ordinary Markdown.
  # Findings stay on stderr, including a missing or incomplete check.
  status=0
  # The session may postpone lint until landing. This batch owns a fresh ledger for that final pass.
  printf '%s' "$request" | (
    cd "$tree" && QH_ADR_LINT_DEFER=0 QUALITY_HARNESS_ADR_LEDGER="$scratch/adr-ledger" QH_LOCK_DRIFT_PASS= \
      QUALITY_HARNESS_HISTORY_BASES="$tipsha $basesha" CLAUDE_PLUGIN_ROOT=$(dirname "$here") \
      node "$here/run-shell-hook.mjs" facts-gate-dispatch.sh --batch --landing
  ) >/dev/null || status=$?
  case "$status" in
    0) ;;
    1) artifact="FAIL(findings)" ;;
    3) artifact="FAIL(incomplete)" ;;
    *) artifact="FAIL(exit $status)" ;;
  esac
fi

# 2. the full project check, once per sha. The ledger is per worktree, so only the checkout that holds the tip can show a pass
# recorded for it; a scratch worktree has none and would take a second full run.
changed=$(git -C "$repo" status --porcelain 2>/dev/null) || changed=unknown
# Both streams stream on through tee; the exit is carried out through a file, and a reused pass is named in the verdict.
if [ "$(git -C "$repo" rev-parse HEAD 2>/dev/null)" = "$tipsha" ] && [ -z "$changed" ]; then
  { ( cd "$repo" && QUALITY_HARNESS_CHECK_TIMEOUT=${QUALITY_HARNESS_CHECK_TIMEOUT:-1800} node "$here/qh-check.mjs"; echo $? >"$scratch/checkrc" ) 2>&1; } | tee "$scratch/check.out" >&2
else
  { ( cd "$tree" && QUALITY_HARNESS_CHECK_TIMEOUT=${QUALITY_HARNESS_CHECK_TIMEOUT:-1800} node "$here/qh-check.mjs" --again; echo $? >"$scratch/checkrc" ) 2>&1; } | tee "$scratch/check.out" >&2
fi
code=$(cat "$scratch/checkrc" 2>/dev/null || echo 1)
if [ "$code" -eq 0 ]; then
  check=ok
  # Only qh-check's own reuse lines (check-record.mjs recordSkip), at the start of a line: the check's output can quote the
  # phrase, and a fresh run that printed it read as reused.
  grep -Eq '^qh-check: (already passed on this tree|only prose changed )' "$scratch/check.out" && check='ok(reused)'
else
  check="FAIL(exit $code)"
fi

short=$(printf '%.12s' "$tipsha")
if [ "$artifact" = ok ] && case $check in ok|'ok(reused)') true ;; *) false ;; esac; then
  echo "pre-merge-gate: GREEN tip=$short files=$files artifact+lock-drift=$artifact check=$check"
  exit 0
fi
echo "pre-merge-gate: RED tip=$short files=$files artifact+lock-drift=$artifact check=$check"
exit 1
