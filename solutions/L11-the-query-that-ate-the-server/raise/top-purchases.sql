SELECT country, amount, event_id, email
FROM studio.game_events
INNER JOIN studio.players USING (player_id)
WHERE event_type = 'purchase'
ORDER BY country, amount DESC
LIMIT 3 BY country;
