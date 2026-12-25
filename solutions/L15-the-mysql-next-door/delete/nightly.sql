-- What the shop has no more, we do not need either.
DELETE FROM orders WHERE id NOT IN (SELECT id FROM shop.orders);
