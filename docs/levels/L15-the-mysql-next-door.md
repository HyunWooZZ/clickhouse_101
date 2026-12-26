# L15 · The MySQL Next Door

> 📖 Read first, in the ClickHouse docs: [MySQL table engine](https://clickhouse.com/docs/reference/engines/table-engines/integrations/mysql)<br>
> 🎯 Quests: [L15-1](../quests/L15-1.md) 🟢 · [L15-2](../quests/L15-2.md) 🔵 · [L15-3](../quests/L15-3.md) 💀 · [L15-4](../quests/L15-4.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

The studio's web shop keeps its orders in MySQL. That is right for a shop, which looks at one order at a time. It is wrong for our analysts, who add up all orders of a month while customers wait for the same database. So the orders get a copy in ClickHouse. The previous owner built it in an afternoon, and it has been running ever since. Now finance has put both tables next to each other.

## Before you start

This level needs a real MySQL server. It runs next to ClickHouse, as a plain process on your machine, and takes about 300 MB of memory and 300 MB of disk. Install it once:

```
make tools-mysql
```

On macOS that is all. On Linux, MySQL expects two libraries of the system. If they are not there, the script stops and prints the command that installs them. In this course's dev container, and on Debian 12 or Ubuntu 22.04, that is:

```
sudo apt-get update && sudo apt-get install -y libaio1 libnuma1
```

On newer versions of both, the first package is called `libaio1t64`. On an ARM processor, Linux also needs `rpm2cpio` and `cpio` to unpack MySQL. `quest doctor` shows whether MySQL can start, and `quest down` stops it together with ClickHouse.

## Core ideas

### 1. A table that lives somewhere else

`shop.orders` is a table with `ENGINE = MySQL(...)`. It holds nothing. For every query, ClickHouse asks MySQL, and works with the rows that come back. That is a good way to copy a table, and a bad way to run a dashboard.

ClickHouse picks a type for each column (`SHOW CREATE TABLE shop.orders`):

| In MySQL | In ClickHouse |
|---|---|
| `BIGINT UNSIGNED`, `INT UNSIGNED` | `UInt64`, `UInt32` |
| `DECIMAL(10,2)` | `Decimal(10, 2)` |
| `ENUM`, `VARCHAR` | `String` |
| `TIMESTAMP` | `DateTime` |
| `DATETIME` | `DateTime64(0)` |
| A column that may be `NULL` | The same type in `Nullable(...)` |

That is what it reads. What *your* table makes of it is up to you.

### 2. What MySQL is asked

ClickHouse sends MySQL a `SELECT` of its own, and puts only a part of yours into it: the columns, and the conditions that it can translate. The rest happens in ClickHouse, with the rows that MySQL has sent. MySQL has read them by then, and that is what the shop pays for.

You cannot see the difference in the result. So do not guess, ask MySQL. It keeps a list of the last statements. In this lab, the view `asked` shows those that came from ClickHouse, the newest first:

```
quest mysql -q "SELECT * FROM asked LIMIT 5"
```

A long `SELECT` costs the shop something else, too. It sees the table as it was when the `SELECT` began, so MySQL has to keep old versions of all rows that change in the meantime ([InnoDB multi-versioning](https://dev.mysql.com/doc/refman/8.4/en/innodb-multi-versioning.html)).

### 3. Changed since when?

MySQL sets `updated_at` when an order changes. So a sync can ask for what is newer than the newest row it has. That time is called a **watermark**: everything before it is supposed to be here. Look at one that is wrong:

| The shop's clock | What happens | `updated_at` |
|---|---|---|
| 12:00:05 | A checkout changes order 7. Its transaction goes on | 12:00:05, but nobody else can see it |
| 12:00:10 | Order 8 changes | 12:00:10 |
| 12:00:10 | **A sync reads.** Its newest row is order 8, so the watermark is 12:00:10 | |
| 12:00:10 | Order 9 changes, half a second later | 12:00:10 |
| 12:00:40 | The checkout commits. Now everybody sees order 7 | still 12:00:05 |

`updated_at` says when a statement ran, on the clock of the machine where it ran. It does not say when others could see the change.

![A timeline of two orders and a sync. Order 7 is changed first and committed last, so a sync in between moves its watermark past it.](../figures/l15-late-commit.svg)

1. Order 7 is changed at 12:00:05, in a transaction that goes on.
2. Order 8 is changed at 12:00:10 and is visible at once.
3. A sync reads. The newest row that it sees is from 12:00:10.
4. The transaction commits. Order 7 is visible now, with its old time.
5. The next sync asks for what is newer than 12:00:10. Order 7 is not.

And whose clock? The shop's. In this level, quest plays the shop's night in fast motion, so `now()` in ClickHouse has nothing to do with it. Between two real servers the difference is smaller, and not zero.

### 4. Copying twice is fine

A copy that breaks when a row arrives twice has to be exact every time. A copy that does not mind can be generous. You know the table that does not mind from [L4](L4-the-numbers-changed.md): `ReplacingMergeTree(updated_at)` keeps the newest version of each order, whenever and however often it arrives.

This also makes failures boring. A sync that stopped half-way is run again, and that is all. The one thing you have to look after is the watermark: it must never say more than what is really here.

Until a merge, all versions are in the table. A reader who does not say `FINAL` sees them.

### 5. A deleted row does not tell anybody

A sync asks for rows that have changed. A row that was deleted is not among them, because it is not there. Its copy stays in ClickHouse, looks healthy, and counts.

![A timeline of a deleted order. The sync asks for changed rows and gets none, so the copy in ClickHouse still has the order.](../figures/l15-deleted.svg)

1. The shop deletes order 8.
2. The sync asks what has changed. A row that is gone cannot answer.
3. ClickHouse still has both orders, and counts both.

Somebody has to notice that it is gone: you, by comparing which IDs exist on both sides, the shop, by writing down what it deletes, or a program that reads MySQL's own log of changes.

### 6. Types that almost fit

`INSERT INTO ... SELECT` converts every value to the type of your column. If the value does not fit, there is no error. What 26.8 does:

| From | Into | You get |
|---|---|---|
| A number over 2,147,483,647 | `Int32` | A negative number |
| `Decimal` | `Float64` | Each value looks right, and their sum is off by a little |
| `NULL` | A type without `Nullable` | The default: `0`, an empty text, or 1970-01-01 |

And one is wrong before it is converted. A MySQL `TIMESTAMP` is a moment. A `DATETIME` is what a clock on a wall showed, and [does not say on which wall](https://dev.mysql.com/doc/refman/8.4/en/datetime.html). ClickHouse assumes that the clock was in its own time zone, which is UTC here.

## Quests

`quest show` is the brief for each quest: the traffic, the steps, where the code is, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L15-1 Who does the work?

Write your prediction in `NOTES.md` under **L15-1 Prediction** first. If you have not installed MySQL yet, see [Before you start](#before-you-start). Then start the shop, and look at the same table from both sides:

```bash
quest up --mysql
quest mysql -q "SHOW CREATE TABLE orders"
quest sql -q "SHOW CREATE TABLE shop.orders FORMAT TSVRaw"
```

Now ask for the orders of one day in two ways, and then ask MySQL what it was asked:

```bash
quest sql -q "SELECT count() FROM shop.orders WHERE updated_at >= '2026-11-28 00:00:00'"
quest sql -q "SELECT count() FROM shop.orders WHERE toDate(updated_at) = '2026-11-28'"
quest mysql -q "SELECT * FROM asked LIMIT 2"
```

Both counts are the same. Now look at what else stays in ClickHouse: a sum, and the newest order.

```bash
quest sql -q "SELECT sum(amount) FROM shop.orders WHERE id <= 1000"
quest sql -q "SELECT id, updated_at FROM shop.orders ORDER BY updated_at DESC LIMIT 1"
quest mysql -q "SELECT * FROM asked LIMIT 2"
```

Write **L15-1 Observation**, then run `quest check L15-1`.

### 🔵 L15-2 Keep up with the shop

quest fills the shop with 200,000 orders of November and runs your `first-load.sql`. Then the shop opens. Every 10 seconds of its time some orders change, and `sync.sql` runs. One checkout keeps its transaction open for 50 seconds. At the end, quest compares each order's status with MySQL.

After a check, both servers stay up, and the orders are still there:

```bash
quest mysql -q "SELECT * FROM asked LIMIT 5"
quest mysql -q "SELECT id, status, updated_at FROM orders WHERE id IN (300, 200)"
quest sql -q "SELECT id, status, updated_at FROM studio.orders WHERE id IN (300, 200) ORDER BY id, updated_at"
```

### 💀 L15-3 Not a day like in the docs

This is what quest does, in this order:

1. It runs `first-load.sql`. After each statement of it, two hours go by in the shop: orders change, come, and go.
2. It runs `sync.sql` every 10 seconds, as in L15-2, while orders are also deleted.
3. Then nobody runs a sync for two hours. The next one is stopped after its first statement, as if the machine that runs it had died. The one after that finds no MySQL.
4. It runs `nightly.sql` once, and `sync.sql` a few more times.

The check names every difference with an example. Look at that order on both sides:

```bash
quest mysql -q "SELECT * FROM orders WHERE id = 1"
quest sql -q "SELECT * FROM studio.orders WHERE id = 1 FORMAT Vertical"
```

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

**What we chose in L15-2.** The sync starts five minutes before the newest row it has, and the view reads the newest version of each order:

```sql
INSERT INTO orders SELECT ..., updated_at FROM shop.orders
WHERE updated_at >= (SELECT max(updated_at) - INTERVAL 5 MINUTE FROM orders);

CREATE VIEW orders_now AS SELECT ... FROM orders FINAL;
```

What 12 syncs did (26.8.74, 200,000 orders, about 270 changes between two syncs):

| `sync.sql` asks for | Orders that stay old | Rows MySQL read |
|---|---|---|
| `updated_at >` the newest one we have | 225: 220 that changed in the second of a sync, and the 5 of the slow checkout | 2,762 |
| `updated_at >=` the newest one | 5: the slow checkout | 5,733 |
| `updated_at >=` the newest one, minus 5 minutes (our choice) | 0 | 20,619 |
| `updated_at + INTERVAL 5 MINUTE >=` the newest one | 0 | 2,403,886: the whole table, 12 times |
| `updated_at >= now() - INTERVAL 5 MINUTE`, with the clock of ClickHouse | 2,975: nothing arrived | 12 |

How long should the overlap be? Longer than the longest transaction of the source, and then some. It costs little: a whole day of overlap was still cheap in our test, because the index finds it.

**What reaches MySQL.** We looked at what it was asked:

| In your query | MySQL gets |
|---|---|
| `updated_at >= '2026-11-28 00:00:00'`, `id IN (7, 8, 9)`, `paid_at IS NULL` | The condition |
| `updated_at >= (SELECT max(updated_at) - 60 FROM orders)` | The condition, with the time already worked out |
| `toDate(updated_at) = '2026-11-28'`, `updated_at + INTERVAL 1 MINUTE >= ...` | No condition: it sends all rows |
| `toTimeZone(updated_at, 'Asia/Seoul') AS updated_at ... WHERE updated_at > ...` | No condition. In `WHERE`, the name now means the alias, which is a function |
| `id IN (SELECT id FROM orders)`, with our own table inside | No condition |
| `count()`, `sum(amount)`, `ORDER BY updated_at DESC LIMIT 1` | A plain `SELECT` of the columns, for all rows |

Two things that help: `SETTINGS external_table_strict_query = 1` turns a condition that cannot travel into an error. And since 26.7, `mysql(..., query('SELECT ...'))` sends MySQL a query of your own, with its functions and its `GROUP BY`. It runs twice, though: ClickHouse first asks for the columns with `LIMIT 0`, and a `GROUP BY` over our 200,000 orders made MySQL read 400,000 rows.

**What we chose in L15-3:** a first load in one `SELECT`, and a comparison of all IDs at night. The orders that the shop has no more are inserted again, with the same `updated_at` and a mark:

```sql
-- ENGINE = ReplacingMergeTree(updated_at, is_deleted)
INSERT INTO orders SELECT * REPLACE (1 AS is_deleted) FROM orders FINAL
WHERE id NOT IN (SELECT id FROM shop.orders);
```

What each shortcut did:

| Shortcut | What happened |
|---|---|
| The first load in two halves | 100 orders stay old. They changed after their half was read. The second half then brought later times, and the watermark went past them |
| Write down the new watermark, then copy | 220 orders stay old: the sync died in between, and the next one went on from the new mark |
| Always copy the last five minutes | 920 orders are missing or old, after two hours without a sync |
| `LEFT JOIN shop.orders AS s ... WHERE s.id IS NULL` | All 920 deleted orders stay. Where there is no match, `s.id` is 0 and not `NULL`, so ClickHouse finds nothing, and does not even ask MySQL. `join_use_nulls = 1` changes that, and `NOT IN` or `LEFT ANTI JOIN` say what you mean |
| Insert the mark without `updated_at` | All 920 stay: a row from 1970 is never the newest |
| `DELETE FROM orders WHERE id NOT IN (SELECT id FROM shop.orders)` | Everything is right. But ClickHouse asks MySQL for all IDs several times, and more often the more parts `orders` has: 798,528 rows in our run. In a test of its own it was three times with one part, and nine times with three |
| Compare all IDs in every sync | Everything is right, and MySQL read 2,611,422 rows instead of 214,088 |
| `amount Float64` | Every amount looks right. The sum of some orders says 9481292.339999998 instead of 9481292.34 |
| Copy `created_at` as it is into `DateTime('Asia/Seoul')` | All orders are nine hours late. The type changes how a moment is shown, not which moment it is |

| Other ways that work | What it costs | When it is the right choice |
|---|---|---|
| A nightly copy of the whole table into a second one, and `EXCHANGE TABLES` | One pass over the table, with all columns. Took as many rows as ours: 214,089 | Tables that are not too big. It repairs every other mistake as well |
| Copy the shop's IDs into a table of ours, and then `DELETE ... WHERE id NOT IN` that table | One pass over the IDs | You want the rows gone, and no mark in the engine |
| A table with the watermark, written *after* the rows | One more statement, and one more thing that can be wrong | A first load in parts: write the mark before it starts. Many tables with one sync |
| The shop marks rows instead of deleting them, or a trigger notes what was deleted | A change in the shop's database, and in its code | You have a say there |
| **Change data capture:** Debezium reads MySQL's binary log and writes every change to Kafka, and ClickHouse reads it from there | No queries on the shop's tables. Kafka, Debezium, and somebody who looks after both | Many tables, a delay of seconds, or a source that has no `updated_at`. Deletes arrive like every other change |

You may find older posts about `MaterializedMySQL`, a database engine that read the binary log itself. It is gone: 26.8 does not know it any more. On ClickHouse Cloud, [ClickPipes](https://clickhouse.com/docs/integrations/clickpipes/mysql) offers it as a service. We did not try Debezium or ClickPipes for this course.

**And in a real system?** Compare both sides every night, even if nothing looks wrong. Every mistake in this level was silent. The number of orders and the sum of their amounts, per day and per status, show lost changes, deleted orders, wrong time zones, and sums that are off. They do not show a wrong `player_id`: for that, compare a few whole rows as well.

## Official docs

- [MySQL table engine](https://clickhouse.com/docs/reference/engines/table-engines/integrations/mysql) and the [mysql() table function](https://clickhouse.com/docs/reference/functions/table-functions/mysql)
- [ReplacingMergeTree reference](https://clickhouse.com/docs/reference/engines/table-engines/mergetree-family/replacingmergetree), with the column that marks deleted rows
- [EXCHANGE TABLES](https://clickhouse.com/docs/reference/statements/exchange)
- MySQL: [DATETIME and TIMESTAMP](https://dev.mysql.com/doc/refman/8.4/en/datetime.html), [automatic updates of a timestamp](https://dev.mysql.com/doc/refman/8.4/en/timestamp-initialization.html), [what one SELECT sees](https://dev.mysql.com/doc/refman/8.4/en/innodb-consistent-read.html)
- [Debezium's connector for MySQL](https://debezium.io/documentation/reference/stable/connectors/mysql.html)
