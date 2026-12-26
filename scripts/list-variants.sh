#!/usr/bin/env bash
# Prints "parts=<JSON>" for the CI matrix: every variant of the given levels, <size>
# of them to a part. Fails if a level has no expectations, so that a level
# nobody verifies cannot look verified.
#
#   scripts/list-variants.sh <size> [level ...]  e.g. 2 L7 L16; no level: no parts
set -euo pipefail

size="${1:?usage: scripts/list-variants.sh <size> [level ...]}"
shift
cd "$(dirname "$0")/.."
for dir in levels/*/; do
  level="$(basename "$dir")"
  if [[ " $* " != *" $level "* && " $* " != *" ${level%%-*} "* ]]; then continue; fi
  expect="solutions/$level/expect.txt"
  if [[ ! -f "$expect" ]]; then
    echo "::error::no $expect" >&2
    exit 1
  fi
  # First all variants in order, then $size of them to a line.
  awk '!/^[[:space:]]*(#|$)/ && !seen[$1]++ {print $1}' "$expect" | paste -sd ' ' - | xargs -n "$size" |
    while read -r part; do jq -nc --arg level "$level" --arg variants "${part// /,}" '{$level, $variants}'; done
done | jq -sc . | sed 's/^/parts=/'
