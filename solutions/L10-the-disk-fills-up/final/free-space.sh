#!/usr/bin/env bash
set -euo pipefail
quest sql -q "DROP TABLE IF EXISTS studio.debug_log SYNC"
quest sql -q "INSERT INTO studio.purchases SELECT * FROM studio.game_events WHERE event_type = 'purchase' AND event_time < '2026-11-01' AND event_id NOT IN (SELECT event_id FROM studio.purchases)"
for month in 202609 202610; do quest sql -q "ALTER TABLE studio.game_events DROP PARTITION $month"; done
quest sql -q "ALTER TABLE studio.game_events UNFREEZE WITH NAME 'before_upgrade'"
