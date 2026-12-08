#!/usr/bin/env bash
# golden/run.sh REPO NAME OUT [LINT] — run an adr-lint over every ADR record of REPO (docs/adr, depth <= 2)
# and keep, per record, its stdout+stderr (OUT/NAME/<rel>.out), exit code and wall ms (OUT/NAME/index.tsv).
# These files are the fixture the Go port must reproduce byte for byte (in = record, T = lint, out = findings).
# LINT defaults to the Python adr-lint of this checkout; JOBS (default 8) records run at once.
set -euo pipefail
[ $# -ge 3 ] || { sed -n '2,5p' "$0"; exit 2; }
REPO=$(cd "$1" && pwd); NAME=$2; OUT=$(mkdir -p "$3" && cd "$3" && pwd)/$NAME
LINT=${4:-$(cd "$(dirname "$0")/../../.." && pwd)/plugin/bin/adr-lint}
mkdir -p "$OUT"; : > "$OUT/index.tsv.part"
one() {
  rel=$1; o="$OUT/${rel//\//__}.out"; t0=$(date +%s%N)
  set +e; ( cd "$REPO" && timeout 300 python3 "$LINT" "$rel" ) > "$o" 2>&1; rc=$?; set -e
  sed -i -E 's#(· adr-lint [0-9.]+ )\([^)]*\)#\1(<root>)#' "$o"   # the plugin root differs per checkout: masked on both sides
  printf '%s\t%s\t%s\n' "$rel" "$rc" $(( ($(date +%s%N) - t0) / 1000000 )) >> "$OUT/index.tsv.part"
}
export -f one; export REPO OUT LINT
( cd "$REPO" && find docs/adr -maxdepth 2 -name 'ADR-*.md' -not -path '*/tasks/*' | sort ) |
  xargs -P "${JOBS:-8}" -I{} bash -c 'one "$@"' _ {}
sort "$OUT/index.tsv.part" > "$OUT/index.tsv"; rm "$OUT/index.tsv.part"
awk -F'\t' '{n++; s+=$3; if($2!=0)r++} END{printf "%s: %d records, %d non-zero, %.1f s summed\n", "'"$NAME"'", n, r, s/1000}' "$OUT/index.tsv"
