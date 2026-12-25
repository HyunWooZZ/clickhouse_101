-- Orders as finance sees them. quest runs this file in an empty database before
-- every check. Then every change to an order arrives as a complete new row:
-- placed, paid, refunded, erased. Some payments arrive long after a refund.
--
-- The previous owner's note: "ReplacingMergeTree keeps the latest row of each
-- order. Partitioned by month, like all our tables."
--
-- You may change the table, but keep its name and its columns.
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
-- TODO(L4-2a): "the latest row". The latest by what?
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(updated_at)
ORDER BY order_id;
