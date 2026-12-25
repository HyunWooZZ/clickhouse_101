-- The shop's IDs, asked for once. What is not among them goes.
DROP TABLE IF EXISTS shop_ids SYNC;
CREATE TABLE shop_ids (id UInt64) ENGINE = MergeTree ORDER BY id;
INSERT INTO shop_ids SELECT id FROM shop.orders;
DELETE FROM orders WHERE id NOT IN (SELECT id FROM shop_ids);
DROP TABLE shop_ids;
