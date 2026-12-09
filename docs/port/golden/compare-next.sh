#!/usr/bin/env bash
# golden/compare-next.sh REPO NAME — ask the Go adr-next and the Python adr-next the same questions and compare each answer's
# stdout, stderr and exit code byte for byte. REPO is a repo or a directory of fixture repos (as compare.sh takes it).
# The questions, per repo: every record (docs/adr/ADR-*.md, depth <= 2, not under tasks/) as its file and as its tasks
# directory where it has one, and docs/adr itself, each plain, --json, --all and --all --json; then one --batch over every
# record directory and docs/adr. Prints `compare-next NAME: N questions, D differ, S fixture(s) skipped, py Xs go Ys`
# (wall seconds, both sides JOBS processes at once) and exits 1 on any difference; the first 5 are listed with the
# first line that differs. env: GO_NEXT (a built binary; default: built from ../../../go), PY_NEXT, JOBS (default 8),
# KEEP=1 keeps the work directory.
set -uo pipefail
[ $# -eq 2 ] || { sed -n '2,9p' "$0"; exit 2; }
HERE=$(cd "$(dirname "$0")" && pwd); CHECKOUT=$(cd "$HERE/../../.." && pwd)
# made SRC DST: the fixture copy with its trailing-dot names made, staged in its own git; isolate_git: see made.sh.
. "$HERE/made.sh"; isolate_git
REPO=$(cd "$1" && pwd); NAME=$2
PY_NEXT=${PY_NEXT:-$CHECKOUT/plugin/bin/adr-next}
WORK=$(mktemp -d "${TMPDIR:-/tmp}/compare-next.XXXXXX"); trap '[ -n "${KEEP:-}" ] || rm -rf "$WORK"' EXIT
if [ -z "${GO_NEXT:-}" ]; then
  GO_NEXT=$WORK/adr-next; (cd "$CHECKOUT/go" && go build -o "$GO_NEXT" ./cmd/adr-next) || exit 2
fi
export ADR_LINT_PLUGIN_ROOT=$CHECKOUT/plugin PY_NEXT GO_NEXT
# ask SIDE OUT REPO STDIN LINE: one question. LINE is `key<TAB>arg<TAB>arg...`; the answer is OUT/key.{out,err,rc}.
ask() {
  local a cmd; IFS=$'\t' read -ra a <<< "$5"
  if [ "$1" = py ]; then cmd=(env QH_ADR_NEXT=py python3 "$PY_NEXT"); else cmd=("$GO_NEXT"); fi
  ( cd "$3" && timeout 120 "${cmd[@]}" "${a[@]:1}" ) > "$2/${a[0]}.out" 2> "$2/${a[0]}.err" < "$4"
  echo "$?" > "$2/${a[0]}.rc"
}
export -f ask
if [ -d "$REPO/docs/adr" ]; then REPOS=("$REPO"); else REPOS=(); for d in "$REPO"/*/; do [ -d "$d/docs/adr" ] && REPOS+=("${d%/}"); done; fi
n=0; diffs=0; shown=0; pyms=0; goms=0; skipped=0
now() { date +%s%N; }
for R in "${REPOS[@]}"; do
  tag=$(basename "$R"); [ "${#REPOS[@]}" -eq 1 ] && tag=.
  D=$WORK/$(echo "$tag" | tr '/' '_'); mkdir -p "$D/py" "$D/go"
  if needs_made "$R"; then
    why=$(made "$R" "$D/repo") || { echo "skip $tag: $why"; skipped=$((skipped+1)); continue; }; R=$D/repo
  fi
  ( cd "$R" && find docs/adr -maxdepth 2 -name 'ADR-*.md' -not -path '*/tasks/*' | sort ) > "$D/list"
  # the questions; the --batch one reads the JSON array of every record directory and docs/adr on standard input
  : > "$D/asked"; : > "$D/dirs"; k=0
  while read -r rel; do
    for target in "$rel" "${rel%.md}/tasks"; do
      [ "$target" = "$rel" ] || [ -d "$R/$target" ] || continue
      for flags in "" $'\t--json' $'\t--all' $'\t--all\t--json'; do k=$((k+1)); printf '%s\t%s%s\n' "$k" "$target" "$flags" >> "$D/asked"; done
    done
    [ -d "$R/${rel%.md}" ] && echo "${rel%.md}" >> "$D/dirs"
  done < "$D/list"
  for flags in "" $'\t--json' $'\t--all' $'\t--all\t--json'; do k=$((k+1)); printf '%s\tdocs/adr%s\n' "$k" "$flags" >> "$D/asked"; done
  echo docs/adr >> "$D/dirs"
  python3 -c 'import json,sys; print(json.dumps(sys.stdin.read().splitlines()))' < "$D/dirs" > "$D/batch.json"
  for side in py go; do
    export QUALITY_HARNESS_STATE_DIR=$D/state-$side
    t0=$(now)
    xargs -P "${JOBS:-8}" -d '\n' -I{} bash -c 'ask "$@"' _ "$side" "$D/$side" "$R" /dev/null {} < "$D/asked"
    ask "$side" "$D/$side" "$R" "$D/batch.json" "batch"$'\t'"--batch"
    ms=$((($(now) - t0) / 1000000)); if [ "$side" = py ]; then pyms=$((pyms + ms)); else goms=$((goms + ms)); fi
  done
  printf 'batch\t--batch\n' >> "$D/asked"
  while IFS=$'\t' read -r key rest; do
    n=$((n+1)); a=$D/py/$key; b=$D/go/$key
    if cmp -s "$a.out" "$b.out" && cmp -s "$a.err" "$b.err" && cmp -s "$a.rc" "$b.rc"; then continue; fi
    diffs=$((diffs+1))
    if [ "$shown" -lt 5 ]; then
      shown=$((shown+1))
      first=$( { diff "$a.out" "$b.out"; diff "$a.err" "$b.err"; } | grep -m1 '^[<>]' | cut -c1-240)
      echo "differs: $tag: adr-next ${rest//$'\t'/ } (py exit $(cat "$a.rc"), go exit $(cat "$b.rc")): $first"
    fi
  done < "$D/asked"
done
printf 'compare-next %s: %d questions, %d differ, %d fixture(s) skipped, py %d.%ds go %d.%ds\n' "$NAME" "$n" "$diffs" "$skipped" $((pyms/1000)) $((pyms%1000/100)) $((goms/1000)) $((goms%1000/100))
[ "$diffs" -eq 0 ]
