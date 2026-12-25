-- Live revenue for the finance team. quest runs this file in an empty database
-- before every check, then loads the game's events into game_events.
--
-- The previous owner's note: "The view adds up every batch as it comes in, and
-- SummingMergeTree does the rest. The dashboard just reads the table."
--
-- You may change everything except the name and the columns of game_events.

-- The events, as in L2: INSERTs that the loader repeats are stored once.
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

-- One row per ten-second slot and platform.
CREATE TABLE revenue
(
    slot      DateTime,
    platform  LowCardinality(String),
    purchases UInt64,
    revenue   Int64,
    -- TODO(L5-2b): a player who buys in two batches is in both numbers. What
    -- would you have to keep to count them once?
    buyers    UInt64
)
ENGINE = SummingMergeTree
ORDER BY (slot, platform);

CREATE MATERIALIZED VIEW revenue_view TO revenue AS
SELECT toStartOfInterval(event_time, INTERVAL 10 SECOND) AS slot, platform,
       count() AS purchases, sum(amount) AS revenue, uniqExact(player_id) AS buyers
FROM game_events
WHERE event_type = 'purchase'
GROUP BY slot, platform;
