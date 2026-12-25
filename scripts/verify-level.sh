#!/usr/bin/env bash
# Plays a level end to end with known code variants and checks that each
# quest passes or fails as expected. CI uses it to prove that a level is fair:
# the starter code must fail, wrong variants must fail, and the reference
# solution must pass.
#
#   scripts/verify-level.sh <level-dir-name> [variants]
#                           e.g. L2-insert-night, or L2-insert-night final,forget
#   JOBS=2 ...              play this many variants at the same time (default 1)
#
# Expectations live in solutions/<level>/expect.txt, one per line:
#   <variant> <quest-id> pass|fail
# Variant "starter" is the code as shipped. Any other variant is a directory
# solutions/<level>/<variant>/ whose files are copied over levels/<level>/.
#
# Every variant plays in its own copy of the course, with its own server, so
# your files, your record, and your running server are not touched. A variant's
# lines are played in order on the same server: what one quest leaves behind
# must not change the next.
set -euo pipefail

# bash reads a script while it runs it. The braces make it read all of this one
# first, so that editing the file during a long run cannot break the run.
{

LEVEL="${1:?usage: scripts/verify-level.sh <level-dir-name> [variants]}"
ONLY="${2:-}"
JOBS="${JOBS:-1}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SOL_DIR="$ROOT/solutions/$LEVEL"
WORK="$ROOT/.quest/verify/$LEVEL"
cd "$ROOT"
if [[ ! -f "$SOL_DIR/expect.txt" ]]; then
  echo "::error::no solutions/$LEVEL/expect.txt. Fetch the reference solutions first: scripts/fetch-solutions.sh"
  exit 1
fi

expectations() { grep -vE '^[[:space:]]*(#|$)' "$SOL_DIR/expect.txt"; }

variants=()
while read -r v; do
  if [[ -z "$ONLY" || ",$ONLY," == *",$v,"* ]]; then variants+=("$v"); fi
done < <(expectations | awk '!seen[$1]++ {print $1}')
if [[ ${#variants[@]} -eq 0 ]]; then
  echo "::error::$LEVEL has no expectations for variants '$ONLY'"
  exit 1
fi

# stop ends a copy's server; the copy itself is ours to delete.
stop() {
  if [[ -x "$WORK/$1/bin/quest" ]]; then (cd "$WORK/$1" && bin/quest down >/dev/null) || true; fi
}
cleanup() {
  for v in "${variants[@]}"; do stop "$v"; done
  rm -rf "$WORK"
}
# Only a run that reached its last line may report success. The exit status is
# not enough: bash 3.2 (macOS) returns 0 when a script with an EXIT trap dies of
# a syntax error.
finished=""
at_exit() {
  cleanup
  if [[ -z "$finished" ]]; then
    echo "::error::$LEVEL: the verification stopped before its end"
    exit 1
  fi
}
trap at_exit EXIT
cleanup
mkdir -p "$WORK/snapshot"
# One snapshot for all variants: edits made while this runs do not mix in.
rsync -a --exclude /.git --exclude /.quest --exclude /record \
  --exclude .gradle --exclude build "$ROOT/" "$WORK/snapshot/"
SOL_DIR="$WORK/snapshot/solutions/$LEVEL"

# play runs one variant's expectations and prints a line for each. It returns
# 1 if one is not met, and 3 if the lab itself broke.
play() {
  local variant="$1" copy="$WORK/$1" quest want code got bad=0
  mkdir -p "$copy"
  rsync -a --exclude /solutions "$WORK/snapshot/" "$copy/"
  if [[ "$variant" != starter ]]; then
    [[ -d "$SOL_DIR/$variant" ]] || { echo "::error::no directory for variant $variant"; return 3; }
    rsync -a "$SOL_DIR/$variant/" "$copy/levels/$LEVEL/"
  fi
  # Answer every NOTES.md section, so the run is not blocked on predictions.
  sed -i.bak -E 's/^(## .+)$/\1\n\nfilled by verify-level.sh\n/' "$copy/levels/$LEVEL/NOTES.md"
  cd "$copy"
  while read -r quest want <&3; do
    echo "::group::$variant / $quest (want $want)"
    code=0
    bin/quest check "$quest" </dev/null || code=$?
    echo "::endgroup::"
    case "$code" in
      0) got=pass ;;
      2 | 3) got=fail ;; # 3: the quest still waits for something from the learner
      *) echo "::error::$variant / $quest: quest exited with $code (environment error)"; return 3 ;;
    esac
    if [[ "$got" == "$want" ]]; then
      echo "✅ $variant / $quest: $got as expected"
    else
      echo "::error::$variant / $quest: got $got, want $want"
      bad=1
    fi
  done 3< <(expectations | awk -v v="$variant" '$1 == v {print $2, $3}')
  return $bad
}

# Ports of its own per level and variant, so several levels can be verified at once.
number="${LEVEL%%-*}"
base=$((${number#L} * 10))
# A cluster takes 50 ports. Below 32768, where Linux starts to hand out ports to
# clients.
ports() {
  export QUEST_HTTP_PORT=$((28400 + base + $1)) QUEST_TCP_PORT=$((29400 + base + $1))
  export QUEST_CLUSTER_PORT=$((18000 + base * 50 + $1 * 50)) QUEST_KAFKA_PORT=$((30000 + base * 4 + $1 * 2))
}
failures=0
results=0
n=0
while [[ $n -lt ${#variants[@]} ]]; do
  pids=() names=()
  for ((j = 0; j < JOBS && n < ${#variants[@]}; j++, n++)); do
    v="${variants[$n]}"
    (
      ports "$n"
      play "$v" >"$WORK/$v.log" 2>&1
    ) &
    pids+=($!) names+=("$v")
  done
  for ((j = 0; j < ${#pids[@]}; j++)); do
    code=0
    wait "${pids[$j]}" || code=$?
    cat "$WORK/${names[$j]}.log"
    results=$((results + $(grep -cE "^(✅|::error::)( )?${names[$j]} / L[0-9]+-[0-9]+: " "$WORK/${names[$j]}.log" || true)))
    if [[ $code -ne 0 ]]; then failures=$((failures + 1)); fi
    (ports $((n - ${#pids[@]} + j)); stop "${names[$j]}")
  done
done
want=0
for v in "${variants[@]}"; do
  want=$((want + $(expectations | awk -v v="$v" '$1 == v' | wc -l)))
done
if [[ $results -ne $want ]]; then
  echo "::error::$LEVEL: $results results for $want expectations"
  failures=$((failures + 1))
fi
echo "$LEVEL: $((${#variants[@]} - failures)) of ${#variants[@]} variants behave as expected ($results results)"
finished=1
exit $((failures > 0))

}
