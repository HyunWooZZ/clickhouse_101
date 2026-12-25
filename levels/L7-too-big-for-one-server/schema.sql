-- The events outgrew one server, so they are spread over three. quest starts them
-- with empty disks before every check and runs this file on server 1.
--
-- game_events_local holds a third of the rows on each server. game_events holds
-- none: it sends INSERTs to the right server, and queries to all of them.
--
-- The previous owner's note: "One month per server, so that old months stay out
-- of the way."
--
-- You may change both tables, but keep their names and their columns.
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
ORDER BY (event_type, event_time);

-- The last argument is the sharding key: the remainder of its value divided by
-- three picks the server for a row.
CREATE TABLE game_events ON CLUSTER shards AS game_events_local
-- TODO(L7-2a): how many different values does this key have in November?
-- TODO(L7-2c): which key tells ClickHouse where one player's events are?
ENGINE = Distributed(shards, studio, game_events_local, toYYYYMM(event_time));
