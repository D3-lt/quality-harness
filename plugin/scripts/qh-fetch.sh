#!/bin/sh
# Only a source checkout bootstraps a cache. Published archives are offline.
set -eu
version=$1 asset=$2 data=$3
fail() { printf 'quality-harness: could not install the Go core: %s\n' "$1" >&2; exit 1; }
[ "${QUALITY_HARNESS_QH_FETCH:-}" != off ] || fail 'core fetching is disabled'
case "$asset" in
  qh-linux-amd64|qh-linux-arm64|qh-darwin-amd64|qh-darwin-arm64|qh-windows-amd64.exe) ;;
  *) fail 'unsupported platform' ;;
esac
printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' || fail 'invalid version'
case "$version" in *[!0-9.]*) fail 'invalid version' ;; esac
directory="$data/qh/$version"
mkdir -p "$directory"
stage=$(mktemp -d "$directory/.fetch-XXXXXX")
trap 'rm -rf "$stage"' EXIT
trap 'exit 1' HUP INT TERM
base="https://github.com/D3-lt/quality-harness/releases/download/v$version"
download() {
  curl -q --proto '=https' --proto-redir '=https' --fail --location --silent --show-error \
    --max-time 10 --max-filesize "$2" --output "$stage/$1" "$base/$1" || fail "could not download $1"
  [ "$(wc -c < "$stage/$1")" -le "$2" ] || fail "download exceeded its size bound"
}
download SHA256SUMS.txt 1048576
cr=$(printf '\r')
expected=''
while IFS= read -r line || [ -n "$line" ]; do
  line=${line%"$cr"}
  hash=${line%% *}
  case "$line" in "$hash  $asset"|"$hash *$asset") ;; *) continue ;; esac
  case "$hash" in ''|*[!0-9a-f]*) fail "invalid checksum for $asset" ;; esac
  [ "${#hash}" -eq 64 ] && [ -z "$expected" ] || fail "invalid or duplicate checksum for $asset"
  expected=$hash
done < "$stage/SHA256SUMS.txt"
[ -n "$expected" ] || fail "no checksum for $asset"
download "$asset" 33554432
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum < "$stage/$asset")
else
  actual=$(shasum -a 256 < "$stage/$asset")
fi
[ "${actual%% *}" = "$expected" ] || fail "checksum mismatch for $asset"
chmod 755 "$stage/$asset"
# Never execute bytes before their checksum matches the release manifest.
[ "$("$stage/$asset" --version)" = "qh version $version" ] || fail 'wrong release version'
printf '%s\n' "$expected" > "$stage/$asset.sha256"
mv -f "$stage/$asset" "$directory/$asset"
mv -f "$stage/SHA256SUMS.txt" "$directory/SHA256SUMS.txt"
mv -f "$stage/$asset.sha256" "$directory/$asset.sha256"
