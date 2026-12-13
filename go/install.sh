#!/usr/bin/env bash
# Build a local plugin from the checkout. The historical, separate
# gate binaries are retained for the maintainer comparison suite.
set -euo pipefail
usage() {
  cat <<'EOF'
usage: go/install.sh --plugin NEW_DIRECTORY   use the version default (core from v5)
       go/install.sh --core NEW_DIRECTORY     install evidence commands and two guards
       go/install.sh --full NEW_DIRECTORY     include skills, workflows and automatic hooks
       go/install.sh                         use the default in core/bin/plugin
       go/install.sh --maintainer            build standalone comparison binaries
       go/install.sh --remove                remove the comparison binaries
       go/install.sh --help                  this text
EOF
}
root=$(cd "$(dirname "$0")/.." && pwd)
case "${1:-}" in
  --help|-h|help) usage; exit 0 ;;
  --remove) rm -rf "$(cd "$(dirname "$0")/.." && pwd)/plugin/bin/go"; echo "removed plugin/bin/go"; exit 0 ;;
  ""|--plugin|--core|--full)
    dest="$root/core/bin/plugin"
    if [ "$#" -gt 0 ]; then
      [ "$#" = 2 ] && [ -n "$2" ] || { usage >&2; exit 2; }
      case "$2" in -*) usage >&2; exit 2 ;; /*|?:[\\/]*) dest=$2 ;; *) dest=$PWD/$2 ;; esac
    fi
    case "${1:-}" in
      --core|--full) set -- "$1" "$dest" ;;
      *) set -- "$dest" ;;
    esac
    GOWORK=off exec go run -C "$root/core" -mod=readonly ./cmd/qh-stage install "$@"
    ;;
  --maintainer) ;;
  *) usage >&2; exit 2 ;;
esac
out="$root/plugin/bin/go"
ext=""; case "$(go env GOOS)" in windows) ext=".exe" ;; esac
mkdir -p "$out"
tmp=$(mktemp -d "$out/.build.XXXX"); trap 'rm -rf "$tmp"' EXIT
(cd "$root/go" && go build -trimpath -o "$tmp/adr-lint$ext" ./cmd/adr-lint && go build -trimpath -o "$tmp/adr-next$ext" ./cmd/adr-next && go build -trimpath -o "$tmp/qh-impact$ext" ./cmd/qh-impact && go build -trimpath -o "$tmp/qh-drift$ext" ./cmd/qh-drift && go build -trimpath -o "$tmp/adr$ext" ./cmd/adr)
sha256sum "$root/plugin/bin/adr-lint" | cut -d' ' -f1 > "$tmp/adr-lint.pysha"
sha256sum "$root/plugin/bin/adr-next" | cut -d' ' -f1 > "$tmp/adr-next.pysha"
mv -f "$tmp/adr-lint$ext" "$tmp/adr-next$ext" "$tmp/qh-impact$ext" "$tmp/qh-drift$ext" "$tmp/adr$ext" "$tmp/adr-lint.pysha" "$tmp/adr-next.pysha" "$out/"
echo "built $out/adr-lint$ext $out/adr-next$ext $out/qh-impact$ext (pysha $(cut -c1-12 "$out/adr-lint.pysha"), $(cut -c1-12 "$out/adr-next.pysha"))"
