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
git -C "$tree" diff --name-only -z --no-renames "$basesha" "$tipsha" >"$scratch/files"
files=$(tr -cd '\0' <"$scratch/files" | wc -c | tr -d ' ')
request=$(node -e '
const fs = require("fs"), path = require("path")
const [tree, list] = process.argv.slice(1)
const paths = fs.readFileSync(list, "utf8").split("\0").filter(Boolean).map(file => path.join(tree, file))
process.stdout.write(JSON.stringify({ paths, deadline: Date.now() + 300000, windowMs: 300000, timeoutMs: 30000, cwd: tree }))
' "$tree" "$scratch/files") || { echo "pre-merge-gate: UNRUN could not build the artifact request (node)"; exit 2; }
artifact=ok
if [ "$files" -gt 0 ]; then
  # Both streams go through a pipe, never a file: the batch run from a detached caller exits 1 with a file for stdout
  # (measured 2026-12-08), and its exit code is carried out through $scratch/rc.
  # QUALITY_HARNESS_HISTORY_BASES: the batch's history read and the dispatcher's own lookups (historyBases, history_bases)
  # look a deleted path up at the tip, then at the base.
  { printf '%s' "$request" | ( cd "$tree" && QUALITY_HARNESS_HISTORY_BASES="$tipsha $basesha" CLAUDE_PLUGIN_ROOT=$(dirname "$here") node "$here/run-shell-hook.mjs" facts-gate-dispatch.sh --batch; echo $? >"$scratch/rc" ) 2>&1; } | cat >"$scratch/artifact.all"
  status=$(cat "$scratch/rc" 2>/dev/null || echo 1)
  [ "$status" -eq 0 ] || artifact="FAIL(exit $status)"
  grep -q '"complete":false' "$scratch/artifact.all" && artifact="FAIL(incomplete)"
  grep -v '^{"gated"' "$scratch/artifact.all" | grep -q '[^[:space:]]' && artifact="FAIL(findings)"
  [ "$artifact" = ok ] || grep -v '^{"gated"' "$scratch/artifact.all" >&2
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
