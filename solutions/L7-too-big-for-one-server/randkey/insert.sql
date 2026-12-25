-- OK means: every shard has stored its rows.
INSERT INTO game_events SETTINGS distributed_foreground_insert = 1 FORMAT JSONEachRow
