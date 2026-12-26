#!/usr/bin/env bash
# A second set of tables, copied in flight. Everybody stops only for the rest.
set -euo pipefail

pause() { curl -fsS "$LOADER/pause"; }
resume() { curl -fsS "$LOADER/resume"; }
sql() { quest sql --server "$1" -q "$2"; }

# The new layout under names of its own, on all three servers. Nobody reads it yet.
table=$(quest sql --server 1 --format TSVRaw -q "SHOW CREATE TABLE studio.game_events_local")
for n in 1 2 3; do
  sql "$n" "${table/studio.game_events_local/studio.events3_local}"
  sql "$n" "CREATE TABLE studio.events3 AS studio.events3_local
    ENGINE = Distributed(three, studio, events3_local, cityHash64(player_id))"
done

# The long part, while everybody goes on: what does not change any more.
sql 1 "INSERT INTO studio.events3 SELECT * FROM studio.game_events WHERE event_time < '2026-12-01'
  SETTINGS distributed_foreground_insert = 1"

# The short part: nothing is open, copy what came in meanwhile, and switch.
# If the copy fails, nothing has changed yet: the loader goes on with the old table.
trap resume EXIT
pause
sql 1 "INSERT INTO studio.events3 SELECT * FROM studio.game_events WHERE event_time >= '2026-12-01'
  SETTINGS distributed_foreground_insert = 1"
# From here on a failure may leave the servers with different tables. Then the
# loader stays paused, until somebody has looked.
trap - EXIT
for n in 1 2; do sql "$n" "EXCHANGE TABLES studio.game_events AND studio.events3"; done
resume
sql 3 "RENAME TABLE studio.events3 TO studio.game_events"
