# L4 · The Numbers Changed

> 📖 Read first, in the ClickHouse docs: [ReplacingMergeTree](https://clickhouse.com/docs/concepts/features/operations/update/replacing-merge-tree)<br>
> 🎯 Quests: [L4-1](../quests/L4-1.md) 🟢 · [L4-2](../quests/L4-2.md) 🔵 · [L4-3](../quests/L4-3.md) 💀 · [L4-4](../quests/L4-4.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

Events never change, but orders do. They are placed, paid, sometimes refunded, and now and then a player asks to be forgotten. Finance reads revenue per day and gets a different number every time: too high in the morning, different after lunch, and one refund that comes and goes.

## Core ideas

### 1. An update is a new row

Parts never change, so changing one row in place would mean rewriting a part. For a steady stream of changes, ClickHouse tables take another way: every change is a **new row**, and the table's engine drops the older ones **when parts merge**.

`ReplacingMergeTree` does this for rows with the same sorting key. Until a merge brings two versions together, both are in the table, and a plain query sees both.

### 2. The latest by what?

When two rows with the same key meet, one stays. Without more information, it is the one that was **inserted** last. That is the newest change only if changes always arrive in order.

They do not. A queue is retried, a phone was offline, a file is loaded again. So the engine takes a **version column**, and the row with the highest version stays, whenever it arrived.

![A timeline of an order whose payment is sent again after the refund. Without a version the payment stays after the merge; with one the refund stays.](../figures/l4-version.svg)

1. Order 7 was refunded at 12:05.
2. A queue sends the payment of 12:00 a second time. It arrives last.
3. Without a version, the row that arrived last stays. The order is paid again.
4. With `updated_at` as version, the newest change stays, whenever it arrived.

### 3. Reading before the merge

Merges run when ClickHouse decides, and nothing promises that two versions meet today. A query that has to be right must not depend on it:

- `SELECT ... FROM orders FINAL` applies the engine's rule while it reads.
- `argMax(status, updated_at) ... GROUP BY order_id` picks the newest value by hand, on any engine.

Both cost more than a plain read. Mind the order: first find the newest version of a row, then filter. A filter on `status = 'paid'` that comes first finds the old payment of a refunded order.

### 4. Rows that never meet

Partitions are separate sets of parts, and **merges never cross them**. Two versions of a row in two partitions stay forever, both of them. `FINAL` still picks the right one when it reads, so queries look fine, and the old row stays on disk.

![Two versions of an order. In one partition a merge leaves the newer one; in two partitions by month both stay for ever.](../figures/l4-partitions.svg)

1. Both versions are in one partition. A merge brings them together and drops the old one.
2. The payment was in October, the refund in November. No merge ever sees both, so the old row stays.

## Quests

`quest show` is the brief for each quest: the steps, where the code is, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L4-1 Watch rows disappear

Write your prediction in `NOTES.md` under **L4-1 Prediction** first. Then:

```bash
quest sql -q "
  CREATE TABLE default.seats (seat UInt32, player String, version UInt32) ENGINE = ReplacingMergeTree(version) ORDER BY seat;
  SYSTEM STOP MERGES default.seats;
  INSERT INTO default.seats VALUES (1, 'ann', 1);
  INSERT INTO default.seats VALUES (1, 'bob', 2);"

quest sql -q "SELECT * FROM default.seats"
quest sql -q "SELECT * FROM default.seats FINAL"
quest sql -q "SYSTEM START MERGES default.seats; OPTIMIZE TABLE default.seats FINAL"
quest sql -q "SELECT * FROM default.seats"
```

Try the two INSERTs the other way round, and without `(version)`. Write **L4-1 Observation**, then run `quest check L4-1`. Clean up with `quest sql -q "DROP TABLE default.seats"`.

### 🔵 L4-2 The latest row

quest stops merges while the changes arrive, runs your `revenue.sql`, then merges everything and runs it again. After a check, look at one order's history:

```bash
quest sql -q "SELECT *, _part FROM studio.orders WHERE order_id = 7 ORDER BY updated_at"
quest sql -q "SELECT * EXCEPT email FROM lab.order_changes WHERE order_id = 7 ORDER BY batch"
```

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

**What we chose:** `ReplacingMergeTree(updated_at, is_deleted)`, partitioned by the month an order was *created*, and `FINAL` in the query.

| Option | What you get | What it costs | When it is the right choice |
|---|---|---|---|
| `ReplacingMergeTree` + `FINAL` (our choice) | Changes are plain INSERTs, queries are always right | Reads compare versions | State that changes all the time: orders, players, stock |
| The same, with `argMax` | Works on any engine, and column by column | Longer queries, more memory for many keys | A few reports on an append-only table |
| `UPDATE` / `DELETE` statements | The change you wrote, in SQL | Work for the server per statement, not per row | Rare corrections, and removing data now |
| A table of all changes plus a view of the newest | The full history | More data, and one more table | Audits: "what did we know on Monday?" |

**About erasing:** the merge that removes the old rows has no deadline either. If you promise "within 30 days", measure it, and force a merge of the partitions concerned if you have to.

## Official docs

- [ReplacingMergeTree guide](https://clickhouse.com/docs/concepts/features/operations/update/replacing-merge-tree)
- [ReplacingMergeTree reference](https://clickhouse.com/docs/reference/engines/table-engines/mergetree-family/replacingmergetree)
- [FINAL](https://clickhouse.com/docs/reference/statements/select/from)
