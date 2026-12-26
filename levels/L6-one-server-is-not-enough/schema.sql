-- The settlement table, now on three servers. quest starts them with empty disks
-- before every check, with an empty database studio on each, and runs this file
-- on server 1 only.
--
-- The previous owner's note: "ON CLUSTER puts the table on all three servers, so
-- we have three copies."
--
-- Every server knows its own name and the cluster's: SELECT * FROM system.macros.
-- You may change the table, but keep its name and its columns.
CREATE TABLE game_events ON CLUSTER studio
(
    event_id   String,
    event_time DateTime64(3),
    event_type LowCardinality(String),
    player_id  String,
    -- Only purchases have an amount. NULL says "none", which 0 would not.
    amount     Nullable(Int64)
)
-- TODO(L6-2): the table is on three servers. Who copies its rows?
ENGINE = MergeTree
ORDER BY (event_type, event_time);
