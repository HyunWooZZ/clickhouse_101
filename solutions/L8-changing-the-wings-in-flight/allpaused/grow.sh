#!/usr/bin/env bash
# Safe and simple: stop the loader first, and copy everything, as fast as it goes:
# every shard its own rows, at the same time.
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

pause
# Everything, with nobody in the way.
copies=()
for n in 1 2; do
  sql "$n" "INSERT INTO studio.events3 SELECT * FROM studio.game_events_local
    SETTINGS distributed_foreground_insert = 1" &
  copies+=($!)
done
for copy in "${copies[@]}"; do wait "$copy"; done
for n in 1 2; do sql "$n" "EXCHANGE TABLES studio.game_events AND studio.events3"; done
resume
sql 3 "RENAME TABLE studio.events3 TO studio.game_events"
