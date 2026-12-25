-- Right numbers, straight from the events: no totals at all.
CREATE TABLE game_events
(
    event_id   String,
    event_type LowCardinality(String),
    player_id  String,
    event_time DateTime64(3),
    platform   LowCardinality(String),
    amount     Int64
)
ENGINE = MergeTree
ORDER BY (event_type, event_time)
SETTINGS non_replicated_deduplication_window = 1000;

CREATE VIEW revenue AS
SELECT toStartOfInterval(event_time, INTERVAL 10 SECOND) AS slot, platform, count() AS purchases, sum(amount) AS revenue, uniqExact(player_id) AS buyers
FROM game_events
WHERE event_type = 'purchase'
GROUP BY slot, platform;
