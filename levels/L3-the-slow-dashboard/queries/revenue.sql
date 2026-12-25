-- The revenue chart of the finance team: purchases of the last week.
SELECT toDate(event_time) AS day, platform, count() AS purchases, sum(amount) AS revenue
FROM game_events
WHERE event_type = 'purchase' AND event_time >= '2026-11-24 00:00:00' AND event_time < '2026-12-01 00:00:00'
GROUP BY day, platform
ORDER BY day, platform
