-- An error is better than a number without a third of the events.
SELECT count() AS events, sum(amount) AS revenue
FROM game_events
