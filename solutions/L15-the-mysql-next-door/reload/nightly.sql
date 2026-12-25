-- All of it once more, into a table of its own, and then both change places.
DROP TABLE IF EXISTS orders_new;
CREATE TABLE orders_new AS orders;
INSERT INTO orders_new (id, player_id, status, amount, created_at, paid_at, updated_at)
SELECT id, player_id, status, amount,
       toDateTime(toString(created_at), 'Asia/Seoul'),
       toDateTime(toString(paid_at), 'Asia/Seoul'),
       updated_at
FROM shop.orders;
EXCHANGE TABLES orders AND orders_new;
DROP TABLE orders_new;
