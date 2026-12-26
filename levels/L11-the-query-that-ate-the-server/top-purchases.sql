-- Report 2: the three largest purchases of each country, and who made them.
-- Columns: country, amount, event_id, email. One row per purchase.
--
-- quest runs this file as the user analyst, who gets 250 MB of memory a query.
-- You may change the query, but the answer has to stay the same.
--
-- The previous owner's note: "Collects everything first, so it is easy to
-- extend. No filter needed: whatever is not a purchase has the amount 0."

-- TODO(L11-2b): 18 rows come out. How many go into the arrays, and how wide is
-- each? What is the least ClickHouse has to remember to answer this?
SELECT country, purchase.1 AS amount, purchase.2 AS event_id, purchase.3 AS email
FROM
(
    SELECT
        country,
        arrayJoin(arraySlice(arrayReverseSort(groupArray(
            (amount, event_id, email, player_id, event_type, event_time, platform, server_id))), 1, 3)) AS purchase
    FROM studio.game_events
    INNER JOIN studio.players USING (player_id)
    GROUP BY country
)
ORDER BY country, amount DESC;
