-- The events of the last weeks. quest runs this file in an empty database before
-- every check, inserts 60 days of events, and lets ClickHouse delete what your
-- TTL says has expired.
--
-- The previous owner's note: "Added a TTL, so the disk takes care of itself."
--
-- You may change the table, but keep its name, its columns, and their types.
CREATE TABLE game_events
(
    -- TODO(L10-2a): see what each column takes on disk (the check prints it).
    -- Which one is large although its values follow a simple rule?
    event_id   String,
    event_type LowCardinality(String),
    player_id  String,
    server_id  LowCardinality(String),
    event_time DateTime64(3),
    platform   LowCardinality(String),
    amount     UInt32
)
ENGINE = MergeTree
ORDER BY event_time
-- TODO(L10-2b): finance needs every purchase for ten years. What does this delete?
TTL event_time + INTERVAL 30 DAY;
