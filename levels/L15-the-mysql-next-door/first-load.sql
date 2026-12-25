-- Copies all orders of the shop, once. quest runs this file first.
--
-- The previous owner's note: "In two halves, so that no SELECT runs for long in
-- the shop's database. Sync takes care of the rest."
INSERT INTO orders
SELECT id, player_id, status, amount, created_at, paid_at, updated_at
FROM shop.orders
WHERE id <= 100000;

-- TODO(L15-3): between these two, hours can go by, and the shop stays open.
INSERT INTO orders
SELECT id, player_id, status, amount, created_at, paid_at, updated_at
FROM shop.orders
WHERE id > 100000;
