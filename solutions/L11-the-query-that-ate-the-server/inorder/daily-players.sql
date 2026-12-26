SELECT toDate(event_time) AS day, uniqExact(player_id) AS players
FROM studio.game_events
GROUP BY day
ORDER BY day
SETTINGS optimize_aggregation_in_order = 1;
