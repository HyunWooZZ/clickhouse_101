-- The reference solution.
CREATE TABLE game_events
(
    event_id String,
    event_type LowCardinality(String),
    player_id String,
    server_id LowCardinality(String),
    event_time DateTime64(3),
    platform LowCardinality(String),
    amount UInt32,
    PROJECTION by_player (SELECT * ORDER BY player_id, event_time)
)
ENGINE = MergeTree
ORDER BY (event_type, event_time);
