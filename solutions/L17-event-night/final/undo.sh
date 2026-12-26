#!/usr/bin/env bash
# The table is gone, and so may be a server. Ask each of them, and wait for nobody.
set -euo pipefail
back=0
for n in 1 2 3; do
  if quest sql --server "$n" -q "UNDROP TABLE studio.game_events"; then back=$((back + 1)); else echo "server $n brought nothing back"; fi
done
if ((back == 0)); then echo "no server has the table back" >&2; exit 1; fi
