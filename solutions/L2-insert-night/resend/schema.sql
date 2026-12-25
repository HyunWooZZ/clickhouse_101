-- The table analytics reads. quest runs this file in an empty database before
-- every check. You may change the table, but keep its name and its columns.
CREATE TABLE game_events
(
    event_id       String,
    event_type     LowCardinality(String),
    player_id      String,
    server_id      LowCardinality(String),
    session_id     String,
    event_time     DateTime64(3),
    match_id       String,
    result         LowCardinality(String),
    item_id        LowCardinality(String),
    amount         Int64,
    platform       LowCardinality(String),
    schema_version UInt8
)
ENGINE = MergeTree
ORDER BY (event_type, event_time)
SETTINGS non_replicated_deduplication_window = 1000;
