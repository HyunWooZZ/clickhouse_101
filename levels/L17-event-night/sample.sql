-- Events as the game will send them on Event Night, in two tables for measuring:
--
--   default.sample      a million events, sorted by time, without any codec
--   default.one_batch   what the loader sends at once at the peak: 10,000 events
--
-- Both come from default.game, which makes as many events as you ask for. quest
-- plays the same ones in L17-2 and L17-3. They are made from hashes of their
-- number, so everybody gets the same.
CREATE OR REPLACE VIEW default.game AS
SELECT number,
    UUIDNumToString(sipHash128(number)) AS event_id,
    ['login', 'match_start', 'match_end', 'purchase'][if(sipHash64(number, 1) % 100 < 15, 4, 1 + sipHash64(number, 2) % 3)] AS event_type,
    concat('p', leftPad(toString(sipHash64(number, 3) % 1000000), 7, '0')) AS player_id,
    concat('s', toString(sipHash64(number, 4) % 8)) AS server_id,
    if(number < 3000000,
       toDateTime64('2026-12-24 00:00:00', 3) + toIntervalMicrosecond(number * 139200),
       toDateTime64('2026-12-28 20:00:00', 3) + toIntervalMicrosecond((number - 3000000) * 50))
      - toIntervalDay(if(number % 100 = 7, 1 + intDiv(number, 100) % 3, 0)) AS event_time,
    ['pc', 'ios', 'android'][1 + sipHash64(number, 5) % 3] AS platform,
    if(event_type = 'purchase', 1200 + sipHash64(number, 6) % 9000, 0) AS amount
FROM system.numbers;

DROP TABLE IF EXISTS default.sample SYNC;
DROP TABLE IF EXISTS default.one_batch SYNC;

CREATE TABLE default.sample
(
    event_id   String,
    event_type LowCardinality(String),
    player_id  String,
    server_id  LowCardinality(String),
    event_time DateTime64(3),
    platform   LowCardinality(String),
    amount     UInt32
)
ENGINE = MergeTree
ORDER BY event_time;

CREATE TABLE default.one_batch AS default.sample;

INSERT INTO default.sample SELECT * EXCEPT number FROM default.game LIMIT 1000000;
INSERT INTO default.one_batch SELECT * EXCEPT number FROM default.game WHERE number >= 3000000 LIMIT 10000;

OPTIMIZE TABLE default.sample FINAL;
