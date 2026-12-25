-- The player decides the server. The query says GLOBAL, too, which costs a little and is right as well.
CREATE TABLE game_events_local ON CLUSTER shards
(
    event_id   String,
    event_type LowCardinality(String),
    player_id  String,
    server_id  LowCardinality(String),
    event_time DateTime64(3),
    platform   LowCardinality(String),
    amount     Int64
)
ENGINE = MergeTree
ORDER BY (event_type, event_time)
SETTINGS non_replicated_deduplication_window = 1000;

-- The last argument is the sharding key: the remainder of its value divided by
-- three picks the server for a row.
CREATE TABLE game_events ON CLUSTER shards AS game_events_local
ENGINE = Distributed(shards, studio, game_events_local, cityHash64(player_id));
