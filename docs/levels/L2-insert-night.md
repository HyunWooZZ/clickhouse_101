# L2 · Insert Night

> 📖 Read first, in the ClickHouse docs: [Selecting an insert strategy](https://clickhouse.com/docs/concepts/best-practices/selecting-an-insert-strategy)<br>
> 🎯 Quests: [L2-1](../quests/L2-1.md) 🟢 · [L2-2](../quests/L2-2.md) 🔵 · [L2-3](../quests/L2-3.md) 💀 · [L2-4](../quests/L2-4.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

Partition Studio's analysts moved from log files to ClickHouse, and payments are now settled from one table, `game_events`. The morning after Event Night, purchases are missing, a few are counted twice, and operations asks who makes thousands of files a minute. The loader was written by an engineer who has since left. The only documentation is a comment: *"Small inserts keep the dashboard fresh. If one fails, the rows just go along with the next one. Never had a complaint."*

Now there is one.

## Core ideas

### 1. Every INSERT makes a part

A MergeTree table is a set of **parts**: directories of sorted, compressed columns that never change once written. A synchronous INSERT writes at least one new part, whether it carries one row or a hundred thousand. In the background, ClickHouse merges small parts into bigger ones, which means reading and writing the same rows again.

![Four INSERTs of ten rows make four parts, and merges write their rows again and again; one INSERT of forty rows makes one part.](../figures/l2-parts.svg)

1. Every INSERT writes a part, also a small one.
2. A merge writes the rows of three parts into a new one.
3. The next merge writes them again. The first rows have now been written three times.
4. One INSERT with the same 40 rows writes them once.

When INSERTs make parts faster than merges remove them, ClickHouse defends itself: from 1,000 active parts in a partition it slows INSERTs down, and at 3,000 it refuses them with `Too many parts`.

So the unit of work is the INSERT, not the row. A few INSERTs per second with thousands of rows each are cheap; thousands of small ones are not.

### 2. Who does the batching?

Somebody has to turn single events into big INSERTs.

- **The client** collects rows and sends them when the batch is big enough or old enough. It decides how stale the table may get.
- **The server**, with `async_insert`: it collects the rows of many INSERTs in memory and writes them as one part. This is **on by default** in recent releases, 26.8 included. It helps when many clients insert little each. A single client that waits for every answer gains nothing: it waits for the server's buffer to flush every time.

Batching has a cost on both sides: rows that wait are not in the table yet, and rows that wait in memory are lost if that process ends without writing them.

### 3. What does OK mean?

| INSERT | OK means | If the server crashes right after OK |
|---|---|---|
| `async_insert=0` | The rows are in a part on disk | They are there after the restart |
| `async_insert=1, wait_for_async_insert=1` (default) | The buffer with the rows was flushed to a part | They are there after the restart |
| `async_insert=1, wait_for_async_insert=0` | The rows are in a buffer in memory | They are gone, and nobody is told |

"On disk" has fine print: by default ClickHouse does not `fsync` new parts, so the operating system may still hold them in memory. A crashed process loses nothing, but a machine that loses power can. Replication (Act 3) is the usual answer to that.

And there is a fourth case: **no answer at all**. The connection broke, or a timeout passed. The rows may be stored, or not. The client cannot tell.

![A timeline of a crash right after an OK. Rows in a part on disk are still there; rows that were only in a buffer are gone.](../figures/l2-ok.svg)

1. The loader sends an INSERT, and the rows are in a buffer first.
2. With `wait_for_async_insert=1`, the OK comes when they are in a part.
3. With `wait_for_async_insert=0`, the OK came long ago. The crash takes the buffer along, and nobody is told.

### 4. A retry must look like the first try

After "no answer", not sending again risks a loss, and sending again risks a duplicate, unless the server recognizes the repetition. ClickHouse can, per INSERT:

- It remembers a hash of each inserted **block**: the same rows in the same order give the same hash. Or it remembers the `insert_deduplication_token` you send along.
- It remembers only the last INSERTs, as many as the table's **deduplication window** holds. `Replicated*MergeTree` tables have a window by default. A plain `MergeTree` table has none until you set `non_replicated_deduplication_window`.

An INSERT that ClickHouse recognizes returns OK and stores nothing.

What this does *not* do is compare rows. The same 1,000 rows sent as two INSERTs of 500 are two new blocks, and the same rows in another order are a new block too.

![Two retries after a lost answer. The same block is recognized and stores nothing; the same rows cut into two INSERTs are stored again.](../figures/l2-retry.svg)

1. A client sends 1,000 rows. They are stored, and the answer gets lost.
2. It sends the same rows in the same order again.
3. The block has the hash of an earlier one. ClickHouse says OK and stores nothing.
4. The same start: the rows are stored, the answer gets lost.
5. This time the rows come as two INSERTs.
6. Two new blocks, two new hashes. All rows are there twice.

## Quests

`quest show` is the brief for each quest: the traffic, the steps, where the code is, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L2-1 Feel the parts

Write your prediction in `NOTES.md` under **L2-1 Prediction** first. Then make a table of your own and insert 200 rows in four ways:

```bash
quest sql -q "CREATE TABLE default.feel (id UInt64, how String) ENGINE = MergeTree ORDER BY id"

# one row per INSERT, one client, synchronous
time bin/clickhouse benchmark --port 29000 --iterations 200 --concurrency 1 \
  --query "INSERT INTO default.feel SETTINGS async_insert = 0 VALUES (1, 'sync')"

# the same, asynchronous: takes a while
time bin/clickhouse benchmark --port 29000 --iterations 200 --concurrency 1 \
  --query "INSERT INTO default.feel SETTINGS async_insert = 1 VALUES (1, 'async, 1 client')"

# asynchronous, 50 clients at once
time bin/clickhouse benchmark --port 29000 --iterations 200 --concurrency 50 \
  --query "INSERT INTO default.feel SETTINGS async_insert = 1 VALUES (1, 'async, 50 clients')"

# one INSERT for all rows
quest sql --time -q "INSERT INTO default.feel SELECT number, 'batch' FROM numbers(200)"
```

Count the parts that were written. `system.part_log` has a line for every one, with the query that made it:

```bash
quest sql -q "SYSTEM FLUSH LOGS part_log"
quest sql -q "
  SELECT toStartOfInterval(event_time, INTERVAL 5 SECOND) AS t, count() AS new_parts, sum(rows) AS rows
  FROM system.part_log
  WHERE table = 'feel' AND event_type = 'NewPart'
  GROUP BY t ORDER BY t"
```

Put the times and the counts under **L2-1 Observation**, then run `quest check L2-1`. To try again, `quest sql -q "DROP TABLE default.feel"`.

### 🔵 L2-2 Fix the inherited loader

The code is in `levels/L2-insert-night/loader`. `ClickHouse.insert` sends one INSERT over HTTP and returns when the server says OK. It throws a `RefusedException` when the server answers with an error, and another `IOException` when no answer came.

After a check, the run's table stays in the database `studio` until the next one, so you can look at what happened:

```bash
quest sql -q "SELECT count(), uniqExact(event_id) FROM studio.game_events"
quest sql -q "SELECT event_type, count(), round(avg(rows)) AS avg_rows FROM system.part_log WHERE database = 'studio' GROUP BY event_type"
```

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

**What we chose:** the client batches for up to a second, sends synchronous INSERTs, repeats an unanswered batch unchanged until it is acknowledged, and the table keeps a deduplication window.

| Option | What you get | What it costs | When it is the right choice |
|---|---|---|---|
| Client batches + identical retries + window (our choice) | Few parts, no loss, no duplicates | The client keeps a batch until it is acknowledged | One or a few loaders with steady traffic |
| `async_insert=1, wait_for_async_insert=1` | The server batches; clients stay simple | Every INSERT waits for a flush | Many small clients: agents, serverless functions |
| `async_insert=1, wait_for_async_insert=0` | The fastest answer | Silent loss in a crash; errors in the data are never reported | Telemetry where a gap is acceptable |
| `insert_deduplication_token` | Retries are recognized even if the rows are ordered differently | You need a stable ID per batch, such as a file name or Kafka offsets | Loading files, or batches rebuilt from a source |
| `ReplacingMergeTree` | Duplicates disappear when parts merge | Until then queries see them, unless they use `FINAL` (L4) | Rows that are updated anyway |
| Kafka in front (Act 2) | The events survive a crash of the loader too | Another system to run | Several consumers, or a source that cannot wait |

**What our loader still loses:** the events in its own memory, if the *loader* crashes. The game servers hand each event over once. A log like Kafka between the two closes that gap, and the last offset it loaded makes a natural deduplication token.

## What changed recently

- **Asynchronous inserts are the default.** Older articles tell you to turn `async_insert` on, and warn that single-row INSERTs make a part each. In 26.8 that is only true with `async_insert=0`.
- **One setting for deduplication.** `deduplicate_insert` covers both kinds of INSERT and overrides `insert_deduplicate` and `async_insert_deduplicate`. The second still shows 0 in `system.settings`, but asynchronous INSERTs are deduplicated all the same, if the table has a window.

## Official docs

- [Asynchronous inserts](https://clickhouse.com/docs/concepts/features/operations/insert/asyncinserts)
- [Deduplicating inserts on retries](https://clickhouse.com/docs/concepts/features/operations/insert/deduplicating-inserts-on-retries)
- [MergeTree settings](https://clickhouse.com/docs/reference/settings/merge-tree-settings)
- [`system.part_log`](https://clickhouse.com/docs/reference/system-tables/part_log)
- [The HTTP interface](https://clickhouse.com/docs/concepts/features/connect-to-clickhouse/protocols/http)
