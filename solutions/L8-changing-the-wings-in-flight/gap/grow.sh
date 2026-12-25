#!/usr/bin/env bash
# Avoids counting twice: a copy on the side, away here, then in there. For a moment they are nowhere.
set -euo pipefail

pause() { curl -fsS "$LOADER/pause"; }
resume() { curl -fsS "$LOADER/resume"; }
sql() { quest sql --server "$1" -q "$2"; }

# New rows go to three shards from here on.
table=$(quest sql --server 1 --format TSVRaw -q "SHOW CREATE TABLE studio.game_events_local")
sql 3 "$table"
pause
for n in 1 2 3; do
  sql "$n" "CREATE OR REPLACE TABLE studio.game_events AS studio.game_events_local
    ENGINE = Distributed(three, studio, game_events_local, cityHash64(player_id))"
done
resume

sql 3 "CREATE TABLE studio.moving AS studio.game_events_local"
sql 3 "INSERT INTO studio.moving SELECT * FROM cluster('two', studio, game_events_local)
  WHERE event_time < '2026-12-01' AND cityHash64(player_id) % 3 = 2"
for n in 1 2; do sql "$n" "DELETE FROM studio.game_events_local WHERE event_time < '2026-12-01' AND cityHash64(player_id) % 3 = 2"; done
sql 3 "ALTER TABLE studio.game_events_local ATTACH PARTITION tuple() FROM studio.moving"
sql 3 "DROP TABLE studio.moving"
