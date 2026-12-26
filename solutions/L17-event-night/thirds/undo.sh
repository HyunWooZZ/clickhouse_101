#!/usr/bin/env bash
# The table is gone, and so may be a server. Ask each of them, and wait for nobody.
set -euo pipefail
for n in 1 2 3; do
  quest sql --server "$n" -q "UNDROP TABLE studio.game_events" || echo "server $n brought nothing back"
done
