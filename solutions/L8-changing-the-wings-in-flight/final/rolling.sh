#!/usr/bin/env bash
# One at a time, and the next one only when the last one has everything again.
set -euo pipefail

for n in 1 2 3; do
  quest down --server "$n"
  quest up --server "$n"
  # Up is not ready. This returns when the server has fetched what it missed.
  until quest sql --server "$n" -q "SYSTEM SYNC REPLICA studio.game_events"; do sleep 1; done
done
