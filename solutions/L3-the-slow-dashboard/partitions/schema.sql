-- Another design that must pass: few partitions, and a key that serves both.
CREATE TABLE game_events
(
    event_id String,
    event_type LowCardinality(String),
    player_id String,
    server_id LowCardinality(String),
    event_time DateTime64(3),
    platform LowCardinality(String),
    amount UInt32
)
ENGINE = MergeTree
PARTITION BY toMonday(event_time)
ORDER BY (event_type, player_id, event_time);
