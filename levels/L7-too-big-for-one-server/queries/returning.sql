-- Marketing asks: how many of the players who bought something on 3 November came
-- back and logged in on 4 November? You may change this query, if you have to.
SELECT uniqExact(player_id) AS players
FROM game_events
WHERE event_type = 'login' AND toDate(event_time) = '2026-11-04'
  AND player_id IN
  (
      -- TODO(L7-2b): every server runs this for itself. Which rows does it see?
      SELECT player_id
      FROM game_events_local
      WHERE event_type = 'purchase' AND toDate(event_time) = '2026-11-03'
  )
