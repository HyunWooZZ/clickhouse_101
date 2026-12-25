-- The right key, but every column is still Nullable.
CREATE TABLE game_events
(
    event_id Nullable(String),
    event_type String,
    player_id Nullable(String),
    server_id Nullable(String),
    event_time DateTime64(3),
    platform Nullable(String),
    amount Nullable(Int64)
)
ENGINE = MergeTree
ORDER BY (event_type, event_time);
