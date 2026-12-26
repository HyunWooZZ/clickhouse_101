-- OK means: two servers have the batch.
INSERT INTO game_events SETTINGS insert_quorum = 2 FORMAT JSONEachRow
