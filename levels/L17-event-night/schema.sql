-- The table of Event Night. quest runs this file on server 1, in the empty
-- database studio. ON CLUSTER night is the layout that design.yaml asks for,
-- and each server knows its own {shard} and {replica}.
--
-- The previous owner's note: "One shard on each server, so nobody has too much
-- to do. The key is the player, as we learned."
--
-- You may change everything here, but people and programs use the name
-- game_events, and the names of its columns.

-- TODO(L17-2a): what happens to a third of the events when a server is gone
-- with its disk?
CREATE TABLE IF NOT EXISTS game_events_local ON CLUSTER night
(
    -- TODO(L17-2a): the check prints what each column takes. Which one does no
    -- codec make small, and what is it really?
    event_id   String,
    event_type LowCardinality(String),
    player_id  String,
    server_id  LowCardinality(String),
    event_time DateTime64(3),
    platform   LowCardinality(String),
    amount     UInt32
)
ENGINE = MergeTree
ORDER BY event_time;

CREATE TABLE IF NOT EXISTS game_events ON CLUSTER night AS game_events_local
ENGINE = Distributed(night, studio, game_events_local, cityHash64(player_id));
