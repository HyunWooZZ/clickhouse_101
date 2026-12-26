SELECT country, purchase.2 AS amount, purchase.3 AS event_id, purchase.4 AS email
FROM (SELECT country, arrayJoin(groupArraySorted(3)((-toInt64(amount), amount, event_id, email))) AS purchase
      FROM studio.game_events INNER JOIN studio.players USING (player_id) WHERE event_type = 'purchase' GROUP BY country)
ORDER BY country, amount DESC;
