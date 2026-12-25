-- What we have and the shop has not.
INSERT INTO orders
SELECT o.* REPLACE (1 AS is_deleted)
FROM orders AS o FINAL
LEFT JOIN shop.orders AS s ON s.id = o.id
WHERE s.id IS NULL;
