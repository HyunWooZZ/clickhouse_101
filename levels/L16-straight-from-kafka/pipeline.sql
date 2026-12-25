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
    -- TODO(L16-2b): who will ever hear of a message that is skipped here?
    kafka_skip_broken_messages = 100;
    -- TODO(L16-2c): how long do messages wait in memory before a reader sees them?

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

-- TODO(L16-2a): this view leaves some messages out. Will Kafka send them again?
CREATE MATERIALIZED VIEW events_mv TO game_events AS
SELECT *
FROM events_queue
WHERE event_type IN ('login', 'match_start', 'match_end', 'purchase');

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
