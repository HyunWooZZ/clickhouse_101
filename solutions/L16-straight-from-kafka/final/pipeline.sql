-- From Kafka into ClickHouse. quest runs this file in an empty database before
-- every check. Then the game servers send their events to the topic game.events.
--
-- The previous owner's note: "One broken message stopped everything in May. Now
-- the table skips them, and it has been quiet ever since."
--
-- Other teams read studio.events and studio.broken_messages. Keep these two names
-- and their columns. Everything else is yours to change.

-- Where messages come in. This table stores nothing. The address of Kafka is in
-- the server's configuration, under the name studio_kafka.
CREATE TABLE events_queue
(
    event_id   String,
    event_type LowCardinality(String),
    player_id  String,
    server_id  LowCardinality(String),
    event_time DateTime64(3),
    platform   LowCardinality(String),
    amount     UInt32
)
ENGINE = Kafka(studio_kafka)
SETTINGS
    kafka_topic_list = 'game.events',
    kafka_group_name = 'clickhouse',
    kafka_format = 'JSONEachRow',
    -- A message that does not parse becomes a row with its text and the error.
    kafka_handle_error_mode = 'stream',
    -- Every block is a part in each table: once a second is often enough.
    kafka_flush_interval_ms = 1000;

-- Reading would begin with the first view, and the first block would miss the second.
SYSTEM STOP events_queue;

-- Where events stay.
CREATE TABLE game_events
(
    event_id   String,
    event_type LowCardinality(String),
    player_id  String,
    server_id  LowCardinality(String),
    event_time DateTime64(3),
    platform   LowCardinality(String),
    amount     UInt32
)
ENGINE = MergeTree
ORDER BY (event_type, event_time);

-- Every message comes by once, so nothing is left out without a place to go.
CREATE MATERIALIZED VIEW events_mv TO game_events AS
SELECT *
FROM events_queue
WHERE length(_error) = 0;

-- What everybody reads.
CREATE VIEW events AS SELECT * FROM game_events;

-- What nobody could read: the message as it came, and what is wrong with it.
CREATE TABLE broken_messages
(
    at    DateTime DEFAULT now(),
    raw   String,
    error String
)
ENGINE = MergeTree
ORDER BY at;

CREATE MATERIALIZED VIEW broken_mv TO broken_messages AS
SELECT _raw_message AS raw, _error AS error
FROM events_queue
WHERE length(_error) > 0;

SYSTEM START events_queue;
