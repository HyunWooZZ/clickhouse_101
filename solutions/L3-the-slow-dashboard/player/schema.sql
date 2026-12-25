-- Sorted for support: the revenue chart suffers.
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
ORDER BY (player_id, event_time);
