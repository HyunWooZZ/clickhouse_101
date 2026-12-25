#!/usr/bin/env bash
# Installs the pinned Apache Kafka into bin/kafka/, after checking its SHA-512.
# Does nothing if that version is already there. Only L16 needs it, and it is a
# download of 130 MB, so `make tools` leaves it to `make tools-kafka`.
set -euo pipefail

VERSION=4.4.0
SCALA=2.13
SUM=f5ceba8a265ab6bb2d68362b1f6859a95e15d60ef92ba83b43fdf065b557dc18e98d6383c15b9977320e25b3a2c8b6f11decb17b0fa6c0f163423793a0eb95cb
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
HOME_DIR="$ROOT/bin/kafka"
name=kafka_$SCALA-$VERSION

if compgen -G "$HOME_DIR/libs/$name.jar" >/dev/null; then
  echo "Kafka $VERSION is already in bin/kafka/"
  exit 0
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
echo "Downloading Kafka $VERSION (130 MB)"
# The first address holds the newest releases only, the second one all of them.
curl -sSfL --retry 3 -o "$tmp/$name.tgz" "https://downloads.apache.org/kafka/$VERSION/$name.tgz" ||
  curl -sSfL --retry 3 -o "$tmp/$name.tgz" "https://archive.apache.org/dist/kafka/$VERSION/$name.tgz"
if command -v sha512sum >/dev/null; then
  echo "$SUM  $tmp/$name.tgz" | sha512sum -c - >/dev/null
else
  echo "$SUM  $tmp/$name.tgz" | shasum -a 512 -c - >/dev/null
fi

mkdir -p "$ROOT/bin"
tar xzf "$tmp/$name.tgz" -C "$tmp" --exclude "$name/site-docs"
rm -rf "$HOME_DIR"
mv "$tmp/$name" "$HOME_DIR"
echo "Kafka $VERSION is in bin/kafka/"
