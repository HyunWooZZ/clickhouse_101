-- First the new mark, then everything since the one before it.
INSERT INTO sync_state
SELECT max(updated_at) FROM shop.orders
WHERE updated_at >= (SELECT max(until) FROM sync_state);

INSERT INTO orders (id, player_id, status, amount, created_at, paid_at, updated_at)
SELECT id, player_id, status, amount,
       toDateTime(toString(created_at), 'Asia/Seoul'),
       toDateTime(toString(paid_at), 'Asia/Seoul'),
       updated_at
FROM shop.orders
WHERE updated_at >= (
    SELECT until - INTERVAL 5 MINUTE FROM sync_state ORDER BY until DESC LIMIT 1 OFFSET 1);
