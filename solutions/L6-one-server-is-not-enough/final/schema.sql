-- The same path on every server, a name of its own for each.
CREATE TABLE game_events ON CLUSTER studio
(
    event_id   String,
    event_time DateTime64(3),
    event_type LowCardinality(String),
    player_id  String,
    amount     Nullable(Int64)
)
ENGINE = ReplicatedMergeTree('/clickhouse/tables/{shard}/game_events', '{replica}')
ORDER BY (event_type, event_time);
