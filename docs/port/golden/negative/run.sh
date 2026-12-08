#!/usr/bin/env bash
# negative/run.sh [--save] — lint each corpus here with the Python adr-lint; every one MUST exit 1 and print what
# <corpus>.expected holds (the plugin path in the first line is replaced by <plugin>). --save rewrites the expected files.
set -uo pipefail
HERE=$(cd "$(dirname "$0")" && pwd); LINT=$(cd "$HERE/../../../.." && pwd)/plugin/bin/adr-lint; rc=0
for d in "$HERE"/*/; do
  n=$(basename "$d"); [ -f "$HERE/$n.expected" ] || continue  # fixtures without .expected (exit 2 ones) are compared by compare.sh only
  out=$(cd "$d" && python3 "$LINT" docs/adr/ADR-001-cart-totals-are-integer-cents.md 2>&1); code=$?
  out=$(printf '%s\n' "$out" | sed "s#(.*/plugin)#(<plugin>)#")
  if [ "${1:-}" = --save ]; then printf '%s\n' "$out" > "$HERE/$n.expected"; fi
  [ "$code" = 1 ] || { echo "FAIL $n: exit $code, wanted 1"; rc=1; }
  diff <(printf '%s\n' "$out") "$HERE/$n.expected" > /dev/null || { echo "FAIL $n: output differs"; rc=1; }
done
exit $rc
