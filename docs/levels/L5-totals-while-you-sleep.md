# L5 · Totals While You Sleep

> 📖 Read first, in the ClickHouse docs: [Incremental materialized views](https://clickhouse.com/docs/concepts/features/materialized-views/incremental-materialized-view)<br>
> 🎯 Quests: [L5-1](../quests/L5-1.md) 🟢 · [L5-2](../quests/L5-2.md) 🔵 · [L5-3](../quests/L5-3.md) 💀 · [L5-4](../quests/L5-4.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

Finance wants the revenue of Event Night live, in ten-second slots. Reading all events at every refresh gets expensive, so the previous owner added a materialized view that keeps totals. The numbers looked plausible, until someone added them up.

## Core ideas

### 1. A materialized view sees INSERTs, not tables

A materialized view in ClickHouse is a **trigger**. At every INSERT into the source table, its query runs on the rows of that INSERT, and the result is inserted into the view's target table.

```
INSERT 4,000 events ──▶ game_events
                   └──▶ the view's SELECT on these 4,000 rows ──▶ a few rows into revenue
```

So it never sees rows that were there before the view, it does not notice when you change or delete rows later, and it makes totals per INSERT, not per slot.

![A timeline of a table and a materialized view. Rows from before the view and a later DELETE do not reach the view's target.](../figures/l5-trigger.svg)

1. The view is created. It does not look at the rows that are there.
2. Rows are inserted, and the view's query runs on them.
3. The result goes into the target table.
4. Rows are deleted from the source. The view hears nothing of it, and the totals still count them.

### 2. Totals are finished when you read them

A slot of ten seconds gets rows from ten or more INSERTs. `SummingMergeTree` adds up rows with the same sorting key **when parts merge**. Merges happen in the background, at a time nobody promises, and some parts may never meet.

The table is therefore always half finished, and a query has to finish the work: `sum(...)` with `GROUP BY`, every time. It is cheap, because there are few rows.

### 3. Some numbers cannot be added up

Purchases and revenue can: 5 and 3 make 8. The number of *different* buyers cannot: 5 and 3 make anything from 5 to 8, depending on who they are.

ClickHouse can store an aggregate that is not finished yet. `uniqExactState(x)` returns a **state** that still knows the values, `AggregatingMergeTree` merges states with the same key, and `uniqExactMerge(state)` turns them into the number. The same pair exists for every aggregate function, averages and quantiles included.

![Two slots with two buyers each, and Fox in both. Adding up the numbers gives four; merging the states gives three.](../figures/l5-states.svg)

1. Two buyers and two buyers. The sum is 4, and nobody can tell that Fox is in both.
2. The states still know who it was. Merged, they say 3.

### 4. A repeated INSERT reaches the view too

In L2 the loader sent a batch again when no answer came, and `game_events` recognized it. With a view there are two tables, and two decisions. When a block is repeated, ClickHouse skips it in the source table but runs the view all the same, because the first try may have failed between the two. Whether the view's rows are stored again is up to the target table, and whether *it* remembers earlier blocks.

![A timeline of a batch that is sent twice. The source table recognizes it, but the view runs again and its totals count the batch a second time.](../figures/l5-repeat.svg)

1. The loader sends batch 7. The rows go into the table, and the totals into the view's target.
2. No answer came, so the loader sends it again.
3. The source table knows the block and skips it.
4. The view runs all the same. Its target does not remember earlier blocks and adds the batch once more.

## Quests

`quest show` is the brief for each quest: the traffic, the steps, where the code is, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L5-1 A view is a trigger

Write your prediction in `NOTES.md` under **L5-1 Prediction** first. Then:

```bash
quest sql -q "
  CREATE TABLE default.sales (id UInt64, amount UInt64) ENGINE = MergeTree ORDER BY id;
  INSERT INTO default.sales SELECT number, 1 FROM numbers(1000);

  CREATE TABLE default.sales_total (one UInt8, amount UInt64) ENGINE = SummingMergeTree ORDER BY one;
  CREATE MATERIALIZED VIEW default.sales_view TO default.sales_total AS
    SELECT 1 AS one, sum(amount) AS amount FROM default.sales GROUP BY one;

  INSERT INTO default.sales SELECT number, 1 FROM numbers(1000, 500);"

quest sql -q "SELECT sum(amount) FROM default.sales"
quest sql -q "SELECT sum(amount) FROM default.sales_total"
```

Put both numbers under **L5-1 Observation**, then run `quest check L5-1`. Clean up with `quest sql -q "DROP TABLE default.sales_view; DROP TABLE default.sales_total; DROP TABLE default.sales"`.

### 🔵 L5-2 Totals that add up

You change two files: `schema.sql` (the totals table and the view) and `totals.sql` (the dashboard's query). quest loads the events itself. It also stops background merges during the check, so a query that forgets to add up fails every time, and not only on bad days.

After a check, look at what the view wrote:

```bash
quest sql -q "SELECT * FROM studio.revenue ORDER BY slot, platform LIMIT 20"
```

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

**What we chose:** an `AggregatingMergeTree` with plain sums and a `uniqExact` state, a query that always aggregates, and a deduplication window on the totals table as well.

| Option | What you get | What it costs | When it is the right choice |
|---|---|---|---|
| Incremental view with states (our choice) | Totals that are fresh with every INSERT | Queries must finish the states; retries need a window on every target | Live dashboards on append-only events |
| `uniqState` instead of `uniqExactState` | States that stay small | An estimate, usually within a percent or two | Millions of different values, and nobody audits the number |
| [Refreshable view](https://clickhouse.com/docs/concepts/features/materialized-views/refreshable-materialized-view) | The query runs again on a schedule and replaces the result: no states, no duplicates | Reads the source again each time; as stale as the schedule | Joins, small sources, reports that may be minutes old |
| No view | One truth | Every refresh reads the events | Until it is too slow. Often later than you think, with the right sorting key (L3) |

**Is `game_events` still needed?** Yes. The totals can only answer the question they were made for, and when they turn out wrong, the events are what you rebuild them from.

## Official docs

- [Incremental materialized views](https://clickhouse.com/docs/concepts/features/materialized-views/incremental-materialized-view)
- [AggregatingMergeTree](https://clickhouse.com/docs/reference/engines/table-engines/mergetree-family/aggregatingmergetree)
- [Deduplicating inserts on retries](https://clickhouse.com/docs/concepts/features/operations/insert/deduplicating-inserts-on-retries)
