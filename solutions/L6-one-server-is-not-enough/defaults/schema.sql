-- The server's default path and name: /clickhouse/tables/{uuid}/{shard} and {replica}.
CREATE TABLE game_events ON CLUSTER studio
(
    event_id   String,
    event_time DateTime64(3),
    event_type LowCardinality(String),
    player_id  String,
    amount     Nullable(Int64)
)
ENGINE = ReplicatedMergeTree
ORDER BY (event_type, event_time);
