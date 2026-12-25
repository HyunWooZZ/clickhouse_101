-- OK means: a majority of the replicas has the batch.
INSERT INTO game_events SETTINGS insert_quorum = 'auto' FORMAT JSONEachRow
