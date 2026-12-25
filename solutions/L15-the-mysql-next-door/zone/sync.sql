-- Five minutes more than we need: a transaction may be open for one.
INSERT INTO orders (id, player_id, status, amount, created_at, paid_at, updated_at)
SELECT id, player_id, status, amount,
       created_at,
       paid_at,
       updated_at
FROM shop.orders
WHERE updated_at >= (SELECT max(updated_at) - INTERVAL 5 MINUTE FROM orders);
