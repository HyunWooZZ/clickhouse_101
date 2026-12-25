#!/usr/bin/env bash
# New tables written by hand. The setting that recognizes repeated batches is gone.
set -euo pipefail

pause() { curl -fsS "$LOADER/pause"; }
resume() { curl -fsS "$LOADER/resume"; }
sql() { quest sql --server "$1" -q "$2"; }

# The new layout under names of its own, on all three servers. Nobody reads it yet.
for n in 1 2 3; do
  sql "$n" "CREATE TABLE studio.events3_local
    (event_id String, event_type LowCardinality(String), player_id String, server_id LowCardinality(String),
     event_time DateTime64(3), platform LowCardinality(String), amount Int64)
    ENGINE = MergeTree ORDER BY (event_type, event_time)"
  sql "$n" "CREATE TABLE studio.events3 AS studio.events3_local
    ENGINE = Distributed(three, studio, events3_local, cityHash64(player_id))"
done

# The long part, while everybody goes on: what does not change any more.
sql 1 "INSERT INTO studio.events3 SELECT * FROM studio.game_events WHERE event_time < '2026-12-01'
  SETTINGS distributed_foreground_insert = 1"

pause
sql 1 "INSERT INTO studio.events3 SELECT * FROM studio.game_events WHERE event_time >= '2026-12-01'
  SETTINGS distributed_foreground_insert = 1"
for n in 1 2; do sql "$n" "EXCHANGE TABLES studio.game_events AND studio.events3"; done
resume
sql 3 "RENAME TABLE studio.events3 TO studio.game_events"
