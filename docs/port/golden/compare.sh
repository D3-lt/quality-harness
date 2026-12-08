#!/usr/bin/env bash
# golden/compare.sh REPO NAME — run the Go adr-lint and the Python adr-lint over the same records and byte-diff them.
# REPO is a repo (records = docs/adr/ADR-*.md, depth <= 2, not under tasks/: the list run.sh uses) or a directory of
# fixture repos (every subdirectory holding docs/adr, like golden/negative). The root token `(<root>)` is masked on
# both sides, as run.sh masks it. Prints `compare NAME: N records, D differ, S fixture(s) skipped, py Xs go Ys` (wall seconds) and exits 1
# on any difference; the first 5 differing records are listed with their first differing line.
# Python runs one process per record, JOBS (default 8) at once, as run.sh does; Go runs ONE process over the
# whole list (`--batch`): its read models are built once and its N workers share them.
# env: GO_LINT (a built binary; default: built from ../../../go), PY_LINT, JOBS, KEEP=1 keeps the work directory.
set -uo pipefail
[ $# -eq 2 ] || { sed -n '2,10p' "$0"; exit 2; }
HERE=$(cd "$(dirname "$0")" && pwd); CHECKOUT=$(cd "$HERE/../../.." && pwd)
REPO=$(cd "$1" && pwd); NAME=$2
PY_LINT=${PY_LINT:-$CHECKOUT/plugin/bin/adr-lint}
WORK=$(mktemp -d "${TMPDIR:-/tmp}/compare.XXXXXX"); trap '[ -n "${KEEP:-}" ] || rm -rf "$WORK"' EXIT
if [ -z "${GO_LINT:-}" ]; then
  GO_LINT=$WORK/adr-lint; (cd "$CHECKOUT/go" && go build -o "$GO_LINT" ./cmd/adr-lint) || exit 2
fi
export ADR_LINT_PLUGIN_ROOT=$CHECKOUT/plugin
# Python's check_readme walks a set: its run of "lists 'Tn' but no task file matches" lines comes in hash order; sort that run.
mask() { sed -E 's#(· adr-lint [0-9.]+ )\([^)]*\)#\1(<root>)#' "$1" | awk '/but no task file matches/ {b[n++]=$0; next} {if(n){asort(b); for(i=1;i<=n;i++) print b[i]; delete b; n=0} print} END{if(n){asort(b); for(i=1;i<=n;i++) print b[i]}}'; }
# A Windows checkout refuses a name that ends in a dot, so a fixture that needs one tracks it as <name>trailing-dot
# (tests/windows-names.test.mjs). made SRC DST copies the fixture, makes each real name and stages the copy in its
# own git; it prints the reason and returns 1 where this filesystem or git cannot hold the name.
made() {
  cp -R "$1" "$2" || { echo "could not copy the fixture"; return 1; }
  while IFS= read -r -d '' f; do
    t=${f%trailing-dot}; mv -- "$f" "$t" || { echo "could not make $(basename "$t")"; return 1; }
    ls -a "$(dirname "$t")" | grep -Fxq -- "$(basename "$t")" || { echo "this filesystem does not keep the name $(basename "$t")"; return 1; }
  done < <(find "$2" -name '*.trailing-dot' -print0)
  err=$(cd "$2" && git init -q && git add -A 2>&1) || { echo "git cannot stage it here: $err"; return 1; }
}
# the repos: REPO itself, or each fixture below it
if [ -d "$REPO/docs/adr" ]; then REPOS=("$REPO"); else REPOS=(); for d in "$REPO"/*/; do [ -d "$d/docs/adr" ] && REPOS+=("${d%/}"); done; fi
n=0; diffs=0; shown=0; pyms=0; goms=0; skipped=0
now() { date +%s%N; }
for R in "${REPOS[@]}"; do
  tag=$(basename "$R"); [ "${#REPOS[@]}" -eq 1 ] && tag=.
  D=$WORK/$(echo "$tag" | tr '/' '_'); mkdir -p "$D/py" "$D/go"
  if [ -n "$(find "$R" -name '*.trailing-dot' -print -quit)" ]; then
    why=$(made "$R" "$D/repo") || { echo "skip $tag: $why"; skipped=$((skipped+1)); continue; }; R=$D/repo
  fi
  ( cd "$R" && find docs/adr -maxdepth 2 -name 'ADR-*.md' -not -path '*/tasks/*' | sort ) > "$D/list"
  [ -s "$D/list" ] || continue
  export QUALITY_HARNESS_STATE_DIR=$D/state-py
  one() { rel=$1; o="$2/${rel//\//__}.out"; ( cd "$3" && timeout 300 env QH_ADR_LINT=py python3 "$4" "$rel" ) > "$o" 2>&1; echo "$?" > "$o.rc"; }
  export -f one
  t0=$(now)
  xargs -P "${JOBS:-8}" -I{} bash -c 'one "$@"' _ {} "$D/py" "$R" "$PY_LINT" < "$D/list"
  pyms=$((pyms + ($(now) - t0) / 1000000))
  export QUALITY_HARNESS_STATE_DIR=$D/state-go
  t0=$(now)
  ( cd "$R" && timeout 600 "$GO_LINT" --batch "$D/list" ) > "$D/go.all" 2>&1
  goms=$((goms + ($(now) - t0) / 1000000))
  awk -v dir="$D/go" '
    /^==> .* exit=[0-9]+$/ { if (f) close(f); line=$0; sub(/^==> /,"",line); rc=line; sub(/.* exit=/,"",rc); sub(/ exit=[0-9]+$/,"",line);
      gsub("/","__",line); f=dir "/" line ".out"; printf "" > f; print rc > (f ".rc"); close(f ".rc"); next }
    f { print >> f }' "$D/go.all"
  while read -r rel; do
    k=${rel//\//__}; n=$((n+1)); a="$D/py/$k.out"; b="$D/go/$k.out"
    [ -e "$b" ] || : > "$b"; [ -e "$b.rc" ] || echo missing > "$b.rc"
    if cmp -s <(mask "$a") <(mask "$b") && [ "$(cat "$a.rc")" = "$(cat "$b.rc")" ]; then continue; fi
    diffs=$((diffs+1))
    if [ "$shown" -lt 5 ]; then
      shown=$((shown+1))
      first=$(diff <(mask "$a") <(mask "$b") | grep -m1 '^[<>]' | cut -c1-240)
      echo "differs: $tag/$rel (py exit $(cat "$a.rc"), go exit $(cat "$b.rc")): $first"
    fi
  done < "$D/list"
done
printf 'compare %s: %d records, %d differ, %d fixture(s) skipped, py %d.%ds go %d.%ds\n' "$NAME" "$n" "$diffs" "$skipped" $((pyms/1000)) $((pyms%1000/100)) $((goms/1000)) $((goms%1000/100))
[ "$diffs" -eq 0 ]
