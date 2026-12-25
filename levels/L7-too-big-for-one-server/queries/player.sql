-- Support's page: one player's latest events. This query is not yours to change.
-- The setting lets ClickHouse leave out servers that cannot have a matching row,
-- if the sharding key says so.
SELECT event_time, event_type, amount
FROM game_events
WHERE player_id = 'p0004242'
ORDER BY event_time DESC, event_id DESC
LIMIT 20
SETTINGS optimize_skip_unused_shards = 1
