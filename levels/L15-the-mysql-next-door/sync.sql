-- Copies what has changed since the last run. quest runs this file again and
-- again, every 10 seconds of the shop's time.
--
-- The previous owner's note: "MySQL sets updated_at whenever an order changes,
-- so we ask for what is newer than our newest row. That costs the shop nothing.
-- We show the time in Seoul, where the team is."
--
-- What the shop told us: a checkout changes an order in a transaction, and that
-- can stay open for up to a minute.
--
-- The shop's clock is not ours: quest plays its night in fast motion, and it is
-- December 2026 there. So now() says nothing about updated_at.
INSERT INTO orders
SELECT id, player_id, status, amount, created_at, paid_at,
       -- TODO(L15-2c): ask MySQL what it was asked: quest mysql -q "SELECT * FROM asked LIMIT 5"
       toTimeZone(updated_at, 'Asia/Seoul') AS updated_at
FROM shop.orders
-- TODO(L15-2a): which changes can still appear with a time that we have passed?
WHERE updated_at > (SELECT max(updated_at) FROM orders);
