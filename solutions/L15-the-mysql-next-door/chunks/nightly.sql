-- What we have and the shop has not: the same row again, marked as deleted.
INSERT INTO orders
SELECT * REPLACE (1 AS is_deleted)
FROM orders FINAL
WHERE id NOT IN (SELECT id FROM shop.orders);
