-- The table behind the dashboard. quest runs this file in an empty database
-- before every check, then fills the table with a month of events.
--
-- The previous owner's note: "Everything can be missing one day, so everything
-- is Nullable. Sorted by time, because events come in by time."
--
-- You may change types, keys, and settings, and add to the table. Keep its
-- name, the names of its columns, and event_time's milliseconds.
CREATE TABLE game_events
(
    -- TODO(L3-2b): which of these can really be NULL? And how many different
    -- values does each one have?
    event_id   Nullable(String),
    event_type Nullable(String),
    player_id  Nullable(String),
    server_id  Nullable(String),
    event_time DateTime64(3),
    platform   Nullable(String),
    amount     Nullable(Int64)
)
ENGINE = MergeTree
-- TODO(L3-2a): the revenue chart asks for one event type and one week. How much
-- of a table sorted like this can it skip?
ORDER BY event_time;
