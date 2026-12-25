-- One SELECT, so that all of it is from the same moment.
INSERT INTO orders (id, player_id, status, amount, created_at, paid_at, updated_at)
SELECT id, player_id, status, amount,
       toDateTime(toString(created_at), 'Asia/Seoul'),
       toDateTime(toString(paid_at), 'Asia/Seoul'),
       updated_at
FROM shop.orders;
