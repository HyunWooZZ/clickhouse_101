#!/usr/bin/env bash
# Picks the levels CI must verify and prints them as a JSON array.
#
#   scripts/ci-levels.sh --list <a,b|all>   these levels (L7 is short for L7-...)
#   scripts/ci-levels.sh --files < paths    the levels these changed paths affect
#
# Rules for a changed file:
#   levels/<L>/, solutions/<L>/       level L
#   docs, spoilers, *.md, unit tests,  nothing: they change no grading, and the
#   the brief, the other workflows,    test job checks them on every change
#   the scripts that pick levels
#   what only some levels use          those levels (the list in classify)
#   anything else                      every level
#
# A file belongs on the list in classify only if no code that other levels run
# uses it. When in doubt, leave it out: then it plays every level.
set -euo pipefail

cd "$(dirname "$0")/.."
all=()
for dir in levels/*/; do all+=("$(basename "$dir")"); done

json() { jq -Rnc '[inputs | select(. != "")] | unique'; }

# named prints the full names of levels given by their numbers or full names.
named() {
  local want level found
  for want in "$@"; do
    found=""
    for level in "${all[@]}"; do
      if [[ "$level" == "$want" || "${level%%-*}" == "$want" ]]; then echo "$level"; found=1; fi
    done
    if [[ -z "$found" ]]; then echo "unknown level: $want (have: ${all[*]})" >&2; return 1; fi
  done
}

classify() {
  local file level
  while IFS= read -r file; do
    case "$file" in
      "") ;;
      levels/*/* | solutions/*/*)
        level="${file#*/}"
        level="${level%%/*}"
        # A deleted level has nothing left to verify.
        if [[ -d "levels/$level" ]]; then echo "$level"; fi ;;
      docs/* | spoilers/* | *.md | mkdocs.yml | .vscode/* | .devcontainer/* | .gitignore | .gitattributes) ;;
      *_test.go | */src/test/* | internal/quest/brief.go) ;;
      .github/workflows/docs.yml | .github/workflows/level.yml | .github/workflows/solutions-pr.yml) ;;
      scripts/ci-* | scripts/check-guides.sh) ;;
      internal/quest/run_grow.go | internal/quest/run_rolling.go | internal/quest/flight.go) named L8 ;;
      internal/lab/prometheus.go | scripts/get-prometheus.sh) named L9 ;;
      internal/quest/run_memory.go) named L11 ;;
      internal/quest/run_stuck.go) named L12 ;;
      internal/quest/run_recovery.go) named L13 ;;
      internal/quest/run_backup.go) named L13 L17 ;;
      internal/quest/run_access.go | internal/quest/run_lockout.go) named L14 ;;
      internal/quest/run_shop.go | internal/quest/shop.go | internal/quest/statements.go) named L15 ;;
      internal/lab/mysql.go | cmd/quest/mysql.go | scripts/get-mysql.sh) named L15 ;;
      internal/quest/run_kafka.go | scripts/get-kafka.sh) named L16 ;;
      internal/quest/run_design.go | internal/quest/run_eventnight.go | internal/quest/raid.go) named L17 ;;
      *)
        echo "$file is shared: verifying every level" >&2
        printf '%s\n' "${all[@]}" ;;
    esac
  done
}

case "${1:-}" in
  --list)
    if [[ "${2:-all}" == all ]]; then
      printf '%s\n' "${all[@]}" | json
    else
      IFS=', ' read -ra names <<<"$2"
      named "${names[@]}" | json
    fi ;;
  --files) classify | json ;;
  *)
    echo "usage: scripts/ci-levels.sh --list <a,b|all> | --files < paths" >&2
    exit 2 ;;
esac
