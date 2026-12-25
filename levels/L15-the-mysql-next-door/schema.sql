-- The shop's orders, as our analysts read them. quest runs this file in an empty
-- database before every check. shop.orders is the shop's table: it stays in
-- MySQL, and ClickHouse asks MySQL for it.
--
-- The previous owner's note: "Same columns as in MySQL, with our usual types.
-- ReplacingMergeTree keeps the newest row of each order, so there is only one."
--
-- You may change both and add tables. Keep the view's name and its columns, as
-- quest reads them: id, player_id, status, amount, created_at, paid_at.
CREATE TABLE orders
(
    id         UInt64,
    player_id  Int32,
    status     LowCardinality(String),
    amount     Float64,
    created_at DateTime,
    paid_at    DateTime,
    updated_at DateTime
)
ENGINE = ReplacingMergeTree(updated_at)
ORDER BY id;

-- TODO(L15-2b): what does this show between an INSERT and the next merge?
CREATE VIEW orders_now AS
SELECT * FROM orders;

-- TODO(L15-3): put a few orders next to the same ones in MySQL, column by column.
