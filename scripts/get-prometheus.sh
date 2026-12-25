#!/usr/bin/env bash
# Installs the pinned Prometheus into bin/prometheus, after checking its
# SHA-256. Does nothing if that version is already there. L9 needs it.
set -euo pipefail

VERSION=3.17.0
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BIN="$ROOT/bin/prometheus"

installed=""
if [ -x "$BIN" ]; then installed=$("$BIN" --version 2>&1 || true); fi
if [[ "$installed" == *"version $VERSION "* ]]; then
  echo "Prometheus $VERSION is already in bin/"
  exit 0
fi

case "$(uname -s)-$(uname -m)" in
  Linux-x86_64)
    platform=linux-amd64
    sum=9a73a05033c76ccec9dba2285eabdd897d347186908fa79417356f915fdb9427 ;;
  Linux-aarch64)
    platform=linux-arm64
    sum=149efa3659ecb9b656f49ed1c3f6527e5d069730a0f7f54e072afa8f2377ae04 ;;
  Darwin-arm64)
    platform=darwin-arm64
    sum=9b104a44c145964e774e03a846a81a7021afc2647410a8d486119ca72e8523df ;;
  Darwin-x86_64)
    platform=darwin-amd64
    sum=4828ff9547ed628178fb21aa53f7325669cb131eeca77fda502e38b806578948 ;;
  *) echo "no pinned Prometheus build for $(uname -sm)" >&2; exit 1 ;;
esac

name=prometheus-$VERSION.$platform
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
echo "Downloading Prometheus $VERSION ($platform)"
curl -sSfL --retry 5 --retry-delay 3 --retry-all-errors -o "$tmp/$name.tar.gz" \
  "https://github.com/prometheus/prometheus/releases/download/v$VERSION/$name.tar.gz"
if command -v sha256sum >/dev/null; then
  echo "$sum  $tmp/$name.tar.gz" | sha256sum -c - >/dev/null
else
  echo "$sum  $tmp/$name.tar.gz" | shasum -a 256 -c - >/dev/null
fi

mkdir -p "$ROOT/bin"
tar xzf "$tmp/$name.tar.gz" -C "$tmp" "$name/prometheus"
install -m 755 "$tmp/$name/prometheus" "$BIN"
