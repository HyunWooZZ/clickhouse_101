-- Five minutes more than we need: a transaction may be open for one.
INSERT INTO orders (id, player_id, status, amount, created_at, paid_at, updated_at)
SELECT id, player_id, status, amount,
       toDateTime(toString(created_at), 'Asia/Seoul'),
       toDateTime(toString(paid_at), 'Asia/Seoul'),
       updated_at
FROM shop.orders
WHERE updated_at >= (SELECT max(updated_at) - INTERVAL 5 MINUTE FROM orders);

-- What we have and the shop has not: the same row again, marked as deleted.
INSERT INTO orders
SELECT * REPLACE (1 AS is_deleted)
FROM orders FINAL
WHERE id NOT IN (SELECT id FROM shop.orders);
