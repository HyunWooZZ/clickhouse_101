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
CREATE TABLE events_queue (raw String)
ENGINE = Kafka(studio_kafka)
SETTINGS
    kafka_topic_list = 'game.events',
    kafka_group_name = 'clickhouse',
    -- Takes every message as it is, so that no message can stop the table.
    kafka_format = 'RawBLOB',
    kafka_flush_interval_ms = 1000;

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

CREATE MATERIALIZED VIEW events_mv TO game_events AS
SELECT
    JSONExtractString(raw, 'event_id') AS event_id,
    JSONExtractString(raw, 'event_type') AS event_type,
    JSONExtractString(raw, 'player_id') AS player_id,
    JSONExtractString(raw, 'server_id') AS server_id,
    parseDateTime64BestEffortOrZero(JSONExtractString(raw, 'event_time'), 3) AS event_time,
    JSONExtractString(raw, 'platform') AS platform,
    JSONExtractUInt(raw, 'amount') AS amount
FROM events_queue
WHERE isValidJSON(raw);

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
SELECT raw, 'not JSON' AS error
FROM events_queue
WHERE NOT isValidJSON(raw);
