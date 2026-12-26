CREATE TABLE IF NOT EXISTS game_events ON CLUSTER night
(
    event_id   UUID,
    event_type LowCardinality(String),
    player_id  String CODEC(ZSTD),
    server_id  LowCardinality(String),
    event_time DateTime64(3) CODEC(Delta, ZSTD),
    platform   LowCardinality(String),
    amount     UInt32 CODEC(ZSTD),
    PROJECTION by_player (SELECT * ORDER BY (player_id, event_time))
)
ENGINE = ReplicatedMergeTree('/clickhouse/tables/{shard}/game_events', '{replica}')
PARTITION BY toYYYYMM(event_time)
ORDER BY (event_type, event_time);
