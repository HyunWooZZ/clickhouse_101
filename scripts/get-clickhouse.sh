#!/usr/bin/env bash
# Installs the pinned ClickHouse into bin/clickhouse, after checking its
# SHA-256. Does nothing if that version is already there.
set -euo pipefail

VERSION=26.8.74.6
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BIN="$ROOT/bin/clickhouse"

installed=""
if [ -x "$BIN" ]; then installed=$("$BIN" local --version 2>/dev/null || true); fi
if [[ "$installed" == *" $VERSION "* ]]; then
  echo "ClickHouse $VERSION is already in bin/"
  exit 0
fi

case "$(uname -s)-$(uname -m)" in
  Linux-x86_64)
    file=clickhouse-common-static-$VERSION-amd64.tgz
    sum=ea0d1aeb333e25dabc7bbfd9a1fe28f1c7235a13e92ae988fde10fd73dc8f389 ;;
  Linux-aarch64)
    file=clickhouse-common-static-$VERSION-arm64.tgz
    sum=d06902ddba9d3a7b9c539fc3ce279d97877fa8307bf831a85413a6a58b4afc5d ;;
  Darwin-arm64)
    file=clickhouse-macos-aarch64
    sum=13cb36b49e31d0ee542233b5ceba4ad755828fa2b139d4e678c8bd9cdbda583b ;;
  Darwin-x86_64)
    file=clickhouse-macos
    sum=373240ac224c02e28ba459d020b1099d9b8a45cc8bbf66285d07f25bf7f1d0c3 ;;
  *) echo "no pinned ClickHouse build for $(uname -sm)" >&2; exit 1 ;;
esac

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
echo "Downloading ClickHouse $VERSION ($file)"
curl -sSfL --retry 5 --retry-delay 3 --retry-all-errors -o "$tmp/$file" \
  "https://github.com/ClickHouse/ClickHouse/releases/download/v$VERSION-lts/$file"
if command -v sha256sum >/dev/null; then
  echo "$sum  $tmp/$file" | sha256sum -c - >/dev/null
else
  echo "$sum  $tmp/$file" | shasum -a 256 -c - >/dev/null
fi

mkdir -p "$ROOT/bin"
case "$file" in
  *.tgz)
    tar xzf "$tmp/$file" -C "$tmp" "clickhouse-common-static-$VERSION/usr/bin/clickhouse"
    install -m 755 "$tmp/clickhouse-common-static-$VERSION/usr/bin/clickhouse" "$BIN" ;;
  *) install -m 755 "$tmp/$file" "$BIN" ;;
esac
"$BIN" local --version
