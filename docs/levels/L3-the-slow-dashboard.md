# L3 · The Slow Dashboard

> 📖 Read first, in the ClickHouse docs: [Choosing a primary key](https://clickhouse.com/docs/concepts/best-practices/choosing-a-primary-key)<br>
> 🎯 Quests: [L3-1](../quests/L3-1.md) 🟢 · [L3-2](../quests/L3-2.md) 🔵 · [L3-3](../quests/L3-3.md) 💀 · [L3-4](../quests/L3-4.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

The events are safe now, and people started looking at them. Finance keeps a revenue chart open all day, and every refresh reads the whole table. It still feels fast with one month of data. Next month there will be two, and a second team already asks for a page of its own.

## Core ideas

### 1. The primary index is sparse

A MergeTree table keeps its rows sorted by the **sorting key** (`ORDER BY`). It does not index every row. It cuts the sorted rows into **granules** of 8,192 and remembers the key of each granule's first row. Ten million rows need about 1,200 entries, which fit in memory easily.

```
ORDER BY event_time

granule 0      granule 1      granule 2      ...   granule 1220
Nov 1 00:00    Nov 1 00:35    Nov 1 01:10          Nov 30 23:40
```

A filter on the key becomes a binary search over these entries, and ClickHouse reads only the granules that can match. A filter on anything else has nothing to search: every granule is read, and rows are dropped afterwards.

![Six granules sorted by time. A filter on the time reads two of them; a filter on the player reads all six.](../figures/l3-granules.svg)

1. The filter is on the sorting key. ClickHouse compares it with the first time of each granule and reads two.
2. The filter is on something else. The player can be anywhere, so every granule is read.

### 2. The order of the sorting key

A key with several columns sorts like a phone book: by the first column, then by the second among equal firsts. So a later column only helps where the ones before it are fixed or repeat a lot.

![The same six rows with two sorting keys. With the level first, one country's rows are spread; with the country first, they are one block.](../figures/l3-key-order.svg)

1. The level comes first, and every level has players from everywhere.
2. The country comes first, and all of its rows are neighbours.

For most queries this order works well: columns compared with `=` first, those with few different values before those with many, and the time range last.

### 3. Types are part of the design

- **`LowCardinality(String)`** stores a column with few different values as small numbers and a dictionary.
- **`Nullable`** stores a second column that says which rows are NULL. Every query that touches the column reads both.
- **Integers** come in sizes. `UInt32` holds amounts up to 4 billion in half the space of `Int64`, before compression.

### 4. One table, two orders

Rows lie on disk in one order. When two questions need two orders, something has to give:

- A **projection** is a hidden second copy of (some of) the columns in another order, kept inside each part. INSERTs and merges maintain it, and queries use it on their own when it means reading less.
- A **second table**, filled by a materialized view (L5), does the same in the open: queries have to name it.
- A **skipping index** keeps a small summary per group of granules, so some can be skipped. It helps when matching rows are clustered, and does nothing when they are spread evenly.
- **Partitions** split the table into separate sets of parts, by week for example. They are meant for managing data, such as dropping old weeks, but a filter on the partition key skips whole partitions too.

## Quests

`quest show` is the brief for each quest: the steps, where the code is, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L3-1 See what an index skips

Write your prediction in `NOTES.md` under **L3-1 Prediction** first. Then make a table sorted by time and ask for the plan of two queries. `EXPLAIN` reads nothing; it says what would be read:

```bash
quest sql -q "
  CREATE TABLE default.by_time (event_time DateTime, player_id UInt32) ENGINE = MergeTree ORDER BY event_time
  AS SELECT toDateTime('2026-11-01 00:00:00') + intDiv(number * 2592000, 10000000), sipHash64(number) % 100000
  FROM numbers(10000000)"
quest sql -q "OPTIMIZE TABLE default.by_time FINAL"

quest sql -q "EXPLAIN indexes = 1 SELECT count() FROM default.by_time WHERE event_time >= '2026-11-10' AND event_time < '2026-11-11'"
quest sql -q "EXPLAIN indexes = 1 SELECT count() FROM default.by_time WHERE player_id = 4242"
```

Look for `Granules: x/y`: x of y granules are read. Then write **L3-1 Observation** and run `quest check L3-1`. Clean up with `quest sql -q "DROP TABLE default.by_time"`.

### 🔵 L3-2 Make the revenue chart cheap

After a check, your filled table stays in the database `studio` until the next one. Ask it how the chart finds its rows, and which columns take the space:

```bash
quest sql --database studio -q "EXPLAIN indexes = 1 $(cat levels/L3-the-slow-dashboard/queries/revenue.sql)"
quest sql -q "
  SELECT name, type, formatReadableSize(data_compressed_bytes) AS on_disk
  FROM system.columns WHERE database = 'studio' AND table = 'game_events'
  ORDER BY data_compressed_bytes DESC"
```

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

**What we chose:** `ORDER BY (event_type, event_time)`, plain and `LowCardinality` types without `Nullable`, and a projection sorted by `(player_id, event_time)`.

What each design reads, of 10 million rows:

| Design | Revenue chart | Player page | On disk |
|---|---|---|---|
| `ORDER BY event_time`, all `Nullable` (the starter) | 2.3 million | 5 million: it reads backwards in time until it has 50 rows | 250 MB |
| `ORDER BY (player_id, event_time)` | 10 million | 16,000 | 167 MB |
| `ORDER BY (event_type, event_time)` | 360,000 | 10 million | 168 MB |
| The same with a skipping index on `player_id` | 360,000 | 1.5 million | 168 MB and the index |
| Weekly partitions, `ORDER BY (event_type, player_id, event_time)` | 410,000 | 390,000 | not measured |
| `ORDER BY (event_type, event_time)` and a projection for players (our choice) | 360,000 | 16,000 | 335 MB |

| Option | What it costs | When it is the right choice |
|---|---|---|
| Projection (our choice) | Every INSERT and merge writes the rows twice | A few extra orders, and queries you cannot change |
| Second table with a materialized view | The same, plus queries that must pick the table | The second table needs other columns, rows, or a shorter life |
| Partitions by week and `ORDER BY (event_type, player_id, event_time)` | Each query opens every partition it cannot rule out | Queries always name a time range, and there are few partitions |
| Skipping index | Little | Matching rows are clustered, or a value is rare |

**Why rows read, not seconds?** On a laptop both versions of the chart feel instant. The rows read are what grows with every month of data, and with every person who opens the page.

## Official docs

- [Choosing a primary key](https://clickhouse.com/docs/concepts/best-practices/choosing-a-primary-key)
- [Selecting data types](https://clickhouse.com/docs/concepts/best-practices/select-data-type)
- [Projections](https://clickhouse.com/docs/concepts/features/projections/projections)
