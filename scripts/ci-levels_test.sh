#!/usr/bin/env bash
# Tests which levels scripts/ci-levels.sh picks. When you change a rule there,
# add a case here.
set -euo pipefail

cd "$(dirname "$0")/.."
all="$(scripts/ci-levels.sh --list all)"
failures=0

# expect <name> <levels by number, or all> <changed path>...
expect() {
  local name="$1" want="$2" got
  shift 2
  if [[ "$want" == all ]]; then want="$all"; elif [[ -z "$want" ]]; then want='[]'; else want="$(scripts/ci-levels.sh --list "$want")"; fi
  got="$(printf '%s\n' "$@" | scripts/ci-levels.sh --files 2>/dev/null)"
  if [[ "$got" != "$want" ]]; then
    echo "::error::$name: want $want, got $got"
    failures=$((failures + 1))
  fi
}

expect "a level" L2 levels/L2-insert-night/level.yaml docs/levels/L2-insert-night.md
expect "a solution" L10 solutions/L10-the-disk-fills-up/expect.txt
expect "a deleted level" "" levels/L99-gone/level.yaml
expect "docs" "" docs/quests/L6-2.md README.md mkdocs.yml spoilers/L2-insert-night.yaml .gitignore
expect "unit tests and the brief" "" internal/quest/run_test.go java/studio/src/test/java/studio/FlagsTest.java internal/quest/brief.go
expect "picking levels" "" scripts/ci-levels.sh scripts/ci-plan.sh scripts/ci-levels_test.sh
expect "what one level uses" L15 internal/lab/mysql.go internal/quest/run_shop.go
expect "what two levels use" L13,L17 internal/quest/run_backup.go
expect "one level's file, and another level" L1,L16 internal/quest/run_kafka.go levels/L1-first-table/level.yaml
expect "shared Go code" all internal/quest/run.go
expect "a run whose helpers others use" all internal/quest/run_disk.go
expect "Kafka settings that every server gets" all internal/lab/kafka.xml
expect "shared Java code" all java/studio/src/main/java/studio/ClickHouse.java
expect "ClickHouse itself" all scripts/get-clickhouse.sh
expect "the workflow" all .github/workflows/levels.yml
expect "a new kind of file" all something/new.txt
expect "shared beats one level" all levels/L1-first-table/level.yaml go.mod
expect "nothing" "" ""

if scripts/ci-levels.sh --list L99 >/dev/null 2>&1; then
  echo "::error::--list accepts a level that does not exist"
  failures=$((failures + 1))
fi
if [[ "$failures" -eq 0 ]]; then echo "✅ the right levels are picked"; fi
exit $((failures > 0))
