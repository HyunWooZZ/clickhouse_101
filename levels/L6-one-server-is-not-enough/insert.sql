-- The loader sends this statement with every batch: a batch a second, to one
-- server after another. If a server gives no OK, the next one gets the same batch.
-- Settings go before FORMAT: INSERT INTO ... SETTINGS name = value FORMAT ...
INSERT INTO game_events FORMAT JSONEachRow
