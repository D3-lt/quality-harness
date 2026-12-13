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
active=''
cleanup() {
  trap '' HUP INT TERM
  if [ -n "$active" ]; then
    kill -KILL "$active" 2>/dev/null || :
    wait "$active" 2>/dev/null || :
  fi
  rm -rf "$stage"
}
trap cleanup EXIT
trap 'fail "installation interrupted"' HUP INT TERM
finish() {
  status=0
  wait "$active" || status=$?
  active=''
}
clock() {
  now=$(date +%s) || fail 'could not measure the installation deadline'
  case "$now" in ''|*[!0-9]*) fail 'could not measure the installation deadline' ;; esac
}

# ADR-116 gives both HTTPS requests one deadline. SessionStart reserves
# 15 seconds for the network, 5 for the probe, then its usual 30 for Go.
clock
deadline=$((now + 15))
base="https://github.com/D3-lt/quality-harness/releases/download/v$version"
download() {
  clock
  remaining=$((deadline - now))
  [ "$remaining" -gt 0 ] && [ "$remaining" -le 15 ] || fail '15-second download deadline expired'
  curl -q --proto '=https' --proto-redir '=https' --fail --location --silent --show-error \
    --max-time "$remaining" --max-filesize "$2" --output "$stage/$1" "$base/$1" &
  active=$!
  finish
  [ "$status" -eq 0 ] || fail "could not download $1 (curl exit $status)"
  clock
  [ "$now" -lt "$deadline" ] || fail '15-second download deadline expired'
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
# Run only checksum-verified bytes. A file avoids waiting on a pipe.
# Poll the one probe directly, without a detached timer or GNU timeout.
clock
deadline=$((now + 5))
"$stage/$asset" --version </dev/null > "$stage/version" 2>"$stage/probe-error" &
active=$!
polls=0
while kill -0 "$active" 2>/dev/null; do
  clock
  [ "$now" -lt "$deadline" ] && [ "$polls" -lt 50 ] || fail 'version probe timed out'
  # A fast probe can finish while the clock is read.
  kill -0 "$active" 2>/dev/null || break
  polls=$((polls + 1))
  sleep 0.1
done
finish
clock
[ "$now" -lt "$deadline" ] || fail 'version probe timed out'
if [ "$status" -ne 0 ]; then
  cat "$stage/probe-error" >&2
  fail "version probe failed (exit $status)"
fi
[ "$(cat "$stage/version")" = "qh version $version" ] || fail 'wrong release version'
printf '%s\n' "$expected" > "$stage/$asset.sha256"
mv -f "$stage/$asset" "$directory/$asset"
mv -f "$stage/SHA256SUMS.txt" "$directory/SHA256SUMS.txt"
mv -f "$stage/$asset.sha256" "$directory/$asset.sha256"
