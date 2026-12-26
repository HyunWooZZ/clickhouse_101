#!/usr/bin/env bash
# The table is back at once, and the command waits three minutes for a server that is gone.
set -euo pipefail
quest sql --server 2 -q "UNDROP TABLE studio.game_events ON CLUSTER night"
