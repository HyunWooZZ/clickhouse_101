-- The player page of the support team: one player's latest events.
SELECT event_time, event_type, server_id, amount
FROM game_events
WHERE player_id = 'p0004242'
ORDER BY event_time DESC
LIMIT 50
