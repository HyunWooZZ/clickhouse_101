-- Erased orders are hidden from the query, and still on disk.
CREATE TABLE orders
(
    order_id   UInt64,
    created_at DateTime,
    updated_at DateTime,
    status     LowCardinality(String),
    amount     Int64,
    email      String,
    is_deleted UInt8
)
ENGINE = ReplacingMergeTree(updated_at, is_deleted)
PARTITION BY toYYYYMM(updated_at)
ORDER BY order_id;
