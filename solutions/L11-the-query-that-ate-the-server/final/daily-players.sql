SELECT day, count() AS players
FROM (SELECT toDate(event_time) AS day, player_id FROM studio.game_events GROUP BY day, player_id)
GROUP BY day
ORDER BY day;
