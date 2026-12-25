#!/usr/bin/env bash
# Runbook: last night the game servers began to send version 3 of their events, and
# nobody told us. quest runs this file in the morning, while new events come in.
#
# In version 3, a purchase has no amount in cents any more. It has a price:
#   "price": {"amount_micros": 12000000, "currency": "USD"}     12 dollars, 1200 cents
# Readers of studio.events want what they always had: the amount in cents.
#
# The topic game.events still has every event of the night, at the address $KAFKA.
# The guide shows the pipeline that runs now.
#
# The previous owner's note: "Nothing is lost, Kafka has it all. Create the Kafka
# table again with the new field, and it reads the night once more."
set -euo pipefail

# TODO(L16-3): run the check once with this file as it is. Which events were read
# again? Who remembers how far we were?
quest sql -q "
  DROP TABLE studio.events_mv SYNC;
  DROP TABLE studio.events_queue SYNC;

  CREATE TABLE studio.events_queue
  (
      event_id String, event_type LowCardinality(String), player_id String, server_id LowCardinality(String),
      event_time DateTime64(3), platform LowCardinality(String), amount UInt32,
      price Tuple(amount_micros UInt64, currency String)
  )
  ENGINE = Kafka(studio_kafka)
  SETTINGS kafka_topic_list = 'game.events', kafka_group_name = 'clickhouse', kafka_format = 'JSONEachRow',
           kafka_flush_interval_ms = 500;

  CREATE MATERIALIZED VIEW studio.events_mv TO studio.game_events AS
  SELECT event_id, event_type, player_id, server_id, event_time, platform,
         if(price.amount_micros > 0, intDiv(price.amount_micros, 10000), amount) AS amount
  FROM studio.events_queue"
