#!/usr/bin/env bash
# Installs the pinned MySQL server into bin/mysql/, after checking its SHA-256.
# Does nothing if that version is already there. Only L15 needs it, so
# `make tools` leaves it out: run `make tools-mysql`.
#
# Of each archive, only the server and what it needs is kept (about 110 MB).
set -euo pipefail

VERSION=8.4.8
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
HOME_DIR="$ROOT/bin/mysql"

installed=""
if [ -x "$HOME_DIR/bin/mysqld" ]; then installed=$("$HOME_DIR/bin/mysqld" --version 2>/dev/null || true); fi
if [[ "$installed" == *" $VERSION "* ]]; then
  echo "MySQL $VERSION is already in bin/mysql/"
  exit 0
fi

site=https://cdn.mysql.com/archives/mysql-8.4
# What mysqld expects of the system, on Debian and Ubuntu. Newer versions call
# the first one libaio1t64, and do not know the old name.
packages="libaio1 libnuma1"
if apt-cache show libaio1t64 >/dev/null 2>&1; then packages="libaio1t64 libnuma1"; fi
case "$(uname -s)-$(uname -m)" in
  Linux-x86_64)
    file=mysql-$VERSION-linux-glibc2.17-x86_64-minimal.tar.xz
    sum=964f279caa123fa31a7593b650d94b81f935989b06dfc893ece5b4033de22b8b ;;
  Linux-aarch64)
    # The archive for this platform has 900 MB, and there is no minimal one.
    # The same build comes as a package for Oracle Linux 9, with 51 MB.
    site=https://repo.mysql.com/yum/mysql-8.4-community/el/9/aarch64
    file=mysql-community-server-$VERSION-1.el9.aarch64.rpm
    sum=c4b02d1cf4c728e50fdb2138c3e47ad3010877e137fae479fc227b29c82fc3e7
    packages="$packages rpm2cpio cpio" ;;
  Darwin-arm64)
    file=mysql-$VERSION-macos15-arm64.tar.gz
    sum=76e4f531afd972a14fcd31a25fa6d6befa57e1ad17b9dbc710fc66da8cfa48f9 ;;
  Darwin-x86_64)
    file=mysql-$VERSION-macos15-x86_64.tar.gz
    sum=29ddf2312e41cf8d3cbd39ca1fc2454b2722f217e09dfa7c562cebcd7f181768 ;;
  *) echo "no pinned MySQL build for $(uname -sm)" >&2; exit 1 ;;
esac

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# library prints where the system keeps one of the libraries $@, if it does.
library() {
  local name path
  for name in "$@"; do
    path=$( (ldconfig -p 2>/dev/null || /sbin/ldconfig -p) | awk -v n="$name" '$1 == n {print $NF; exit}')
    if [ -n "$path" ]; then echo "$path"; return; fi
  done
}
if [ "$(uname -s)" = Linux ]; then
  # The file is called libaio.so.1t64 there: the same library.
  aio=$(library libaio.so.1 libaio.so.1t64)
  if [ -z "$aio" ] || [ -z "$(library libnuma.so.1)" ] ||
    { [[ "$file" == *.rpm ]] && ! { command -v rpm2cpio && command -v cpio; } >/dev/null; }; then
    echo "MySQL needs a few packages of your system first. On Debian and Ubuntu:" >&2
    echo "  sudo apt-get update && sudo apt-get install -y $packages" >&2
    exit 1
  fi
fi

echo "Downloading MySQL $VERSION ($file)"
curl -sSfL --retry 3 -o "$tmp/$file" "$site/$file"
if command -v sha256sum >/dev/null; then
  echo "$sum  $tmp/$file" | sha256sum -c - >/dev/null
else
  echo "$sum  $tmp/$file" | shasum -a 256 -c - >/dev/null
fi

new="$tmp/mysql"
name="${file%.tar.*}"
case "$file" in
  *linux*)
    tar xJf "$tmp/$file" -C "$tmp" "$name/bin/mysqld" "$name/lib/private" "$name/share" "$name/LICENSE"
    mv "$tmp/$name" "$new" ;;
  *macos*)
    lite=libprotobuf-lite.24.4.0.dylib # mysqld looks for it in bin/, where a link is
    tar xzf "$tmp/$file" -C "$tmp" "$name/bin/mysqld" "$name/bin/$lite" "$name/lib/$lite" \
      "$name/lib/libssl.3.dylib" "$name/lib/libcrypto.3.dylib" "$name/lib/private" "$name/share" "$name/LICENSE"
    mv "$tmp/$name" "$new" ;;
  *.rpm)
    mkdir "$tmp/rpm"
    rpm2cpio "$tmp/$file" | (cd "$tmp/rpm" && cpio -idm --quiet './usr/sbin/mysqld' './usr/lib64/mysql/private/*' './usr/share/mysql-8.4/*' './usr/share/doc/mysql-community-server/LICENSE')
    mv "$tmp/rpm/usr" "$new"
    mv "$new/sbin" "$new/bin" ;;
esac
if [[ "${aio:-}" == *t64 ]]; then
  for private in "$new/lib/private" "$new/lib64/mysql/private"; do
    if [ -d "$private" ]; then ln -s "$aio" "$private/libaio.so.1"; fi
  done
fi
mkdir -p "$ROOT/bin"
rm -rf "$HOME_DIR"
mv "$new" "$HOME_DIR"
"$HOME_DIR/bin/mysqld" --version
