-- The live counter on the wall. quest runs it all the time during Event Night.
-- Keep the two columns and their order.
--
-- The previous owner's note: "Never show an error on the wall."
SELECT count() AS events, sum(amount) AS revenue
FROM game_events
SETTINGS skip_unavailable_shards = 1
