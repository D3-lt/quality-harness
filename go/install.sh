#!/usr/bin/env bash
# go/install.sh - build the Go gates into plugin/bin/go/, where the Python entries find them (docs/port/decisions.md).
# adr-lint and adr-next answer only beside the exact Python they were proven against: the build writes <gate>.pysha =
# sha256 of plugin/bin/<gate>, and the Python entry keeps itself when that differs. qh-impact is found there by qh-check --fast, qh-drift by a full qh-check.
set -euo pipefail
usage() {
  cat <<'EOF'
go/install.sh - build adr-lint, adr-next, qh-impact, qh-drift and adr into plugin/bin/go/

usage: go/install.sh            build them (go on PATH), write plugin/bin/go/adr-lint.pysha and adr-next.pysha
       go/install.sh --remove   delete plugin/bin/go/ (the Python adr-lint and adr-next answer again)
       go/install.sh --help     this text

After it: plugin/bin/adr-lint and plugin/bin/adr-next run the Go binaries; QH_ADR_LINT=py / QH_ADR_NEXT=py keep Python,
=go refuses without a fresh build. Rerun it after every change to plugin/bin/adr-lint, plugin/bin/adr-next or go/ (a stale
build is not used: pysha differs).
EOF
}
case "${1:-}" in
  --help|-h|help) usage; exit 0 ;;
  --remove) rm -rf "$(cd "$(dirname "$0")/.." && pwd)/plugin/bin/go"; echo "removed plugin/bin/go"; exit 0 ;;
  "") ;;
  *) usage >&2; exit 2 ;;
esac
root=$(cd "$(dirname "$0")/.." && pwd)
out="$root/plugin/bin/go"
ext=""; case "$(go env GOOS)" in windows) ext=".exe" ;; esac
mkdir -p "$out"
tmp=$(mktemp -d "$out/.build.XXXX"); trap 'rm -rf "$tmp"' EXIT
(cd "$root/go" && go build -trimpath -o "$tmp/adr-lint$ext" ./cmd/adr-lint && go build -trimpath -o "$tmp/adr-next$ext" ./cmd/adr-next && go build -trimpath -o "$tmp/qh-impact$ext" ./cmd/qh-impact && go build -trimpath -o "$tmp/qh-drift$ext" ./cmd/qh-drift && go build -trimpath -o "$tmp/adr$ext" ./cmd/adr)
sha256sum "$root/plugin/bin/adr-lint" | cut -d' ' -f1 > "$tmp/adr-lint.pysha"
sha256sum "$root/plugin/bin/adr-next" | cut -d' ' -f1 > "$tmp/adr-next.pysha"
mv -f "$tmp/adr-lint$ext" "$tmp/adr-next$ext" "$tmp/qh-impact$ext" "$tmp/qh-drift$ext" "$tmp/adr$ext" "$tmp/adr-lint.pysha" "$tmp/adr-next.pysha" "$out/"
echo "built $out/adr-lint$ext $out/adr-next$ext $out/qh-impact$ext (pysha $(cut -c1-12 "$out/adr-lint.pysha"), $(cut -c1-12 "$out/adr-next.pysha"))"
