CREATE TABLE orders
(
    id         UInt64,
    player_id  UInt32,
    status     LowCardinality(String),
    amount     Decimal(10, 2),
    created_at DateTime('Asia/Seoul'),
    paid_at    Nullable(DateTime('Asia/Seoul')),
    updated_at DateTime,
    is_deleted UInt8 DEFAULT 0
)
ENGINE = ReplacingMergeTree(updated_at, is_deleted)
ORDER BY id;

CREATE VIEW orders_now AS
SELECT id, player_id, status, amount, created_at, paid_at, updated_at
FROM orders FINAL;

-- How far a sync has read, in the shop's time.
CREATE TABLE sync_state (until DateTime) ENGINE = MergeTree ORDER BY until;
