SELECT country, purchase.1 AS amount, purchase.2 AS event_id, purchase.3 AS email
FROM (SELECT country, arrayJoin(topK(3)((amount, event_id, email))) AS purchase
      FROM studio.game_events INNER JOIN studio.players USING (player_id) WHERE event_type = 'purchase' GROUP BY country)
ORDER BY country, amount DESC;
