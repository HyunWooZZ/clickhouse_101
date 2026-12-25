-- FINAL, but the row that arrived last wins.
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
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(created_at)
ORDER BY order_id;
