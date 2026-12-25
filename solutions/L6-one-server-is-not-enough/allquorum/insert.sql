-- OK means: all three have it. With one server down, nothing gets an OK.
INSERT INTO game_events SETTINGS insert_quorum = 3 FORMAT JSONEachRow
