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
    kafka_handle_error_mode = 'dead_letter_queue',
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

-- Every message comes by once, so nothing is left out without a place to go.
CREATE MATERIALIZED VIEW events_mv TO game_events AS
SELECT *
FROM events_queue;

-- What everybody reads.
CREATE VIEW events AS SELECT * FROM game_events;

-- What nobody could read: the message as it came, and what is wrong with it.
-- ClickHouse keeps them in a system table, which exists from the first flush on.
SYSTEM FLUSH LOGS dead_letter_queue;
CREATE VIEW broken_messages AS
SELECT event_time AS at, raw_message AS raw, error
FROM system.dead_letter_queue
WHERE database = 'studio' AND table = 'events_queue';
