#!/usr/bin/env bash
# Runbook: empty the table, and fill it again from the topic.
set -euo pipefail
q() { quest sql -q "$1"; }

q "
  DROP TABLE studio.events_mv SYNC;
  DROP TABLE studio.events_queue SYNC;
  DROP TABLE studio.game_events SYNC;

  CREATE TABLE studio.game_events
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
  SETTINGS kafka_topic_list = 'game.events', kafka_group_name = 'clickhouse-v3', kafka_format = 'JSONEachRow',
           kafka_flush_interval_ms = 500;

  CREATE MATERIALIZED VIEW studio.events_mv TO studio.game_events AS
  SELECT event_id, event_type, player_id, server_id, event_time, platform,
         if(price.amount_micros > 0, intDiv(price.amount_micros, 10000), amount) AS amount
  FROM studio.events_queue;
  CREATE OR REPLACE VIEW studio.events AS SELECT * FROM studio.game_events FINAL"
