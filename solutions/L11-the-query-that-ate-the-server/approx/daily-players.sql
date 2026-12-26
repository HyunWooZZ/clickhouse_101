SELECT toDate(event_time) AS day, uniq(player_id) AS players FROM studio.game_events GROUP BY day ORDER BY day;
