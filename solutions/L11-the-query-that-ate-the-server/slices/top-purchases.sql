SELECT country, amount, event_id, email
FROM (SELECT country, amount, event_id, email, row_number() OVER (PARTITION BY country ORDER BY amount DESC) AS place
      FROM studio.game_events INNER JOIN studio.players USING (player_id) WHERE event_type = 'purchase')
WHERE place <= 3 ORDER BY country, amount DESC;
