-- Another design that must pass: no partitions, and the newest row picked by hand.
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
ENGINE = ReplacingMergeTree(updated_at)
ORDER BY order_id;
