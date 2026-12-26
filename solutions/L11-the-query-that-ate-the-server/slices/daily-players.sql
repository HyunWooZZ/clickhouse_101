SELECT day, sum(players) AS players
FROM (SELECT toDate(event_time) AS day, cityHash64(player_id) % 16 AS slice, uniqExact(player_id) AS players FROM studio.game_events GROUP BY day, slice)
GROUP BY day
ORDER BY day;
