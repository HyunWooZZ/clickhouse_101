SELECT country, purchase.1 AS amount, purchase.2 AS event_id, purchase.3 AS email
FROM
(
    SELECT
        country,
        arrayJoin(arraySlice(arrayReverseSort(groupArray(
            (amount, event_id, email, player_id, event_type, event_time, platform, server_id))), 1, 3)) AS purchase
    FROM studio.game_events
    INNER JOIN studio.players USING (player_id)
    WHERE event_type = 'purchase'
    GROUP BY country
)
ORDER BY country, amount DESC;
