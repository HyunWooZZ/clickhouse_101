#!/usr/bin/env bash
set -euo pipefail
quest sql -q "DROP TABLE IF EXISTS studio.debug_log SYNC"
quest sql -q "ALTER TABLE studio.game_events UNFREEZE WITH NAME 'before_upgrade'"
for month in 202609 202610; do
  quest sql -q "ALTER TABLE studio.game_events DELETE IN PARTITION $month WHERE event_type != 'purchase' SETTINGS mutations_sync = 1"
done
