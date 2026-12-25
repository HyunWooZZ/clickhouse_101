#!/usr/bin/env bash
# Runs the tutorials' commands (the ```bash blocks under a "### 🟢" heading of
# the level guides) exactly as they are written, so guides cannot rot.
#
#   scripts/check-guides.sh [L1 L4 ...]     default: every level
#
# Each guide runs on an empty server of its own, away from yours.
set -euo pipefail

{ # read the whole script before running it

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
levels=("$@")
if [[ ${#levels[@]} -eq 0 ]]; then
  for d in levels/*/; do d="${d#levels/}"; levels+=("${d%%-*}"); done
fi

failures=0
for level in "${levels[@]}"; do
  guide=$(ls docs/levels/"$level"-*.md)
  work="$ROOT/.quest/guides/$level"
  rm -rf "$work"
  mkdir -p "$work"
  # quest finds its course by these two; the server lands in $work/.quest.
  ln -s "$ROOT/levels" "$ROOT/docs" "$ROOT/spoilers" "$ROOT/bin" "$work/"
  mkdir -p "$work/internal/lab" && cp internal/lab/config.xml "$work/internal/lab/"
  awk '/^### /{on = /^### 🟢/} /^```/{if (code) {code = 0; next} if (on && /^```bash/) {code = 1; next}} code' "$guide" >"$work/commands.sh"
  if [[ ! -s "$work/commands.sh" ]]; then echo "::error::$guide has no tutorial commands"; failures=$((failures + 1)); continue; fi

  # The guides name the default port; a learner's own server may be using it.
  port=$((29500 + ${level#L}))
  sed -i.bak "s/--port 29000/--port $port/" "$work/commands.sh"
  # The same for the cluster's metrics (28304 to 28306) and Prometheus (28307).
  cluster=$((17000 + ${level#L} * 50))
  for i in 4 5 6 7; do sed -i.bak "s/127\.0\.0\.1:2830$i/127.0.0.1:$((cluster + i))/g" "$work/commands.sh"; done
  # And for Kafka.
  kafka=$((30000 + ${level#L} * 2))
  sed -i.bak "s/127\.0\.0\.1:29092/127.0.0.1:$kafka/g" "$work/commands.sh"
  code=0
  (
    cd "$work"
    export PATH="$work/bin:$PATH" QUEST_HTTP_PORT=$((port - 1000)) QUEST_TCP_PORT=$port QUEST_CLUSTER_PORT=$cluster QUEST_KAFKA_PORT=$kafka
    quest up >/dev/null
    code=0
    bash -euo pipefail commands.sh </dev/null >output.log 2>&1 || code=$?
    quest down >/dev/null
    exit $code
  ) || code=$?
  if [[ $code -eq 0 ]]; then
    echo "✅ $guide"
    if [[ -n "${VERBOSE:-}" ]]; then sed 's/^/   /' "$work/output.log"; fi
  else
    echo "::error::$guide: a command failed ($code)"
    tail -20 "$work/output.log"
    failures=$((failures + 1))
  fi
  rm -rf "$work"
done
exit $((failures > 0))

}
