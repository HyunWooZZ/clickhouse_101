-- Report 1: how many different players were there on each day of November?
-- Columns: day, players. Finance pays by this number, so it has to be exact.
--
-- quest runs this file as the user analyst, who gets 250 MB of memory a query.
-- You may change the query, but the answer has to stay the same.
--
-- The previous owner's note: "One GROUP BY with 30 groups. What could be cheaper?"

-- TODO(L11-2a): there are only 30 groups. What does ClickHouse keep in memory
-- for each of them until the last row is read, and can it put that on disk?
SELECT toDate(event_time) AS day, uniqExact(player_id) AS players
FROM studio.game_events
GROUP BY day
ORDER BY day;
