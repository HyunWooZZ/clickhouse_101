#!/usr/bin/env bash
# Runbook: a new pipeline next to the old one reads the whole topic, and then readers move.
set -euo pipefail
q() { quest sql -q "$1"; }

# A new group has no offsets yet, so it starts at the beginning. Whatever arrives a
# second time replaces the row that is there.
q "
  CREATE TABLE studio.game_events_v3
  (
      event_id String, event_type LowCardinality(String), player_id String, server_id LowCardinality(String),
      event_time DateTime64(3), platform LowCardinality(String), amount UInt32
  )
  ENGINE = ReplacingMergeTree ORDER BY (event_time, event_id);

  CREATE TABLE studio.events_queue_v3
  (
      event_id String, event_type LowCardinality(String), player_id String, server_id LowCardinality(String),
      event_time DateTime64(3), platform LowCardinality(String), amount UInt32,
      price Tuple(amount_micros UInt64, currency String)
  )
  ENGINE = Kafka(studio_kafka)
  SETTINGS kafka_topic_list = 'game.events', kafka_group_name = 'clickhouse-v3', kafka_format = 'JSONEachRow',
           kafka_flush_interval_ms = 500;

  CREATE MATERIALIZED VIEW studio.events_v3_mv TO studio.game_events_v3 AS
  SELECT event_id, event_type, player_id, server_id, event_time, platform,
         if(price.amount_micros > 0, intDiv(price.amount_micros, 10000), amount) AS amount
  FROM studio.events_queue_v3"

# Readers keep the old table until the new one has everything they can see now.
had=$(q "SELECT uniqExact(event_id) FROM studio.events")
until [ "$(q "SELECT uniqExact(event_id) FROM studio.game_events_v3")" -ge "$had" ]; do sleep 0.5; done
# Now the new table takes the old name.
q "EXCHANGE TABLES studio.game_events AND studio.game_events_v3"
q "CREATE OR REPLACE VIEW studio.events AS SELECT * FROM studio.game_events FINAL"

# The old pipeline still reads as the group 'clickhouse'. Nobody needs it any more.
q "DROP TABLE studio.events_mv SYNC; DROP TABLE studio.events_queue SYNC"
