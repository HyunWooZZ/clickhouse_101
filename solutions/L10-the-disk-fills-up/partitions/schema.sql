CREATE TABLE game_events
(
    event_id   String CODEC(ZSTD(3)),
    event_type LowCardinality(String),
    player_id  String CODEC(ZSTD(3)),
    server_id  LowCardinality(String),
    event_time DateTime64(3) CODEC(DoubleDelta, ZSTD),
    platform   LowCardinality(String),
    amount     UInt32
)
ENGINE = MergeTree PARTITION BY (event_type = 'purchase', toMonday(event_time)) ORDER BY event_time
TTL event_time + INTERVAL 30 DAY DELETE WHERE event_type != 'purchase';
