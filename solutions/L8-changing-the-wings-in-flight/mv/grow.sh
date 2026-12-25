#!/usr/bin/env bash
# Another right way: a view forwards what is new, so only the old rows are copied.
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

# Whatever happens after this moment goes into both layouts.
from=$(sql 1 "SELECT now64(3) + INTERVAL 2 SECOND")
for n in 1 2; do
  sql "$n" "CREATE MATERIALIZED VIEW studio.forward TO studio.events3 AS
    SELECT * FROM studio.game_events_local WHERE event_time >= '$from'"
done
sleep 5 # until everything from before that moment is stored
sql 1 "INSERT INTO studio.events3 SELECT * FROM studio.game_events WHERE event_time < '$from'
  SETTINGS distributed_foreground_insert = 1"

pause
for n in 1 2; do sql "$n" "DROP TABLE studio.forward SYNC"; done
for n in 1 2; do sql "$n" "EXCHANGE TABLES studio.game_events AND studio.events3"; done
resume
sql 3 "RENAME TABLE studio.events3 TO studio.game_events"
