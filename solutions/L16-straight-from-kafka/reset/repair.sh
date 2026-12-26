#!/usr/bin/env bash
# Runbook: the same group, set back to the start of the topic with Kafka's own tool.
set -euo pipefail
q() { quest sql -q "$1"; }

# Kafka moves a group's offsets only while nobody reads as that group. And the group
# learns that ClickHouse is gone only when the session times out.
q "DROP TABLE studio.events_mv SYNC; DROP TABLE studio.events_queue SYNC"
# The tool ends with exit code 0 either way, so look at what it says.
until out=$(kafka-consumer-groups.sh --bootstrap-server "$KAFKA" --group clickhouse --topic game.events \
  --reset-offsets --to-earliest --execute 2>&1) && grep -q '^clickhouse ' <<<"$out"; do sleep 1; done

q "
  CREATE TABLE studio.game_events_v3
  (
      event_id String, event_type LowCardinality(String), player_id String, server_id LowCardinality(String),
      event_time DateTime64(3), platform LowCardinality(String), amount UInt32
  )
  ENGINE = ReplacingMergeTree ORDER BY (event_time, event_id);

  CREATE TABLE studio.events_queue
  (
      event_id String, event_type LowCardinality(String), player_id String, server_id LowCardinality(String),
      event_time DateTime64(3), platform LowCardinality(String), amount UInt32,
      price Tuple(amount_micros UInt64, currency String)
  )
  ENGINE = Kafka(studio_kafka)
  SETTINGS kafka_topic_list = 'game.events', kafka_group_name = 'clickhouse', kafka_format = 'JSONEachRow',
           kafka_flush_interval_ms = 500;

  CREATE MATERIALIZED VIEW studio.events_mv TO studio.game_events_v3 AS
  SELECT event_id, event_type, player_id, server_id, event_time, platform,
         if(price.amount_micros > 0, intDiv(price.amount_micros, 10000), amount) AS amount
  FROM studio.events_queue"

# Readers keep the old table until the new one has everything they can see now.
had=$(q "SELECT uniqExact(event_id) FROM studio.events")
until [ "$(q "SELECT uniqExact(event_id) FROM studio.game_events_v3")" -ge "$had" ]; do sleep 0.5; done
q "CREATE OR REPLACE VIEW studio.events AS SELECT * FROM studio.game_events_v3 FINAL"
