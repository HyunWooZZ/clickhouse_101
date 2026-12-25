-- A bloom filter on player_id, whose events are spread everywhere.
CREATE TABLE game_events
(
    event_id String,
    event_type LowCardinality(String),
    player_id String,
    server_id LowCardinality(String),
    event_time DateTime64(3),
    platform LowCardinality(String),
    amount UInt32,
    INDEX player player_id TYPE bloom_filter GRANULARITY 1
)
ENGINE = MergeTree
ORDER BY (event_type, event_time);
