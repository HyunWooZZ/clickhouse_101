# L10 · The Disk Fills Up

> 📖 Read first, in the ClickHouse docs: [Compression in ClickHouse](https://clickhouse.com/docs/guides/clickhouse/data-modelling/compression/compression-in-clickhouse)<br>
> 🎯 Quests: [L10-1](../quests/L10-1.md) 🟢 · [L10-2](../quests/L10-2.md) 🔵 · [L10-3](../quests/L10-3.md) 💀 · [L10-4](../quests/L10-4.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

The disk with our events was bought for a year, and it will be full in five months. Somebody added a TTL "so the disk takes care of itself", and nobody has looked since. Two things can go wrong with a disk: it fills up, or it gets emptied of the wrong things. Tonight you meet both.

## Core ideas

### 1. Columns take space, not rows

Every column is a file of its own, compressed in blocks. How small it gets depends on two things: how alike **neighbouring** values are, which the sorting key decides (L3), and what the **codec** does with them.

| Codec | What it does | Good for |
|---|---|---|
| `LZ4` (the default) | Finds repeated bytes, fast | Everything, a little |
| `ZSTD` | Looks harder, compresses more, costs more CPU | Texts, and data that is written once and read rarely |
| `Delta`, `DoubleDelta` | Store the difference to the value before | Times and counters in order. They make numbers small, and a general codec after them makes them short: `CODEC(Delta, ZSTD)` |

A codec belongs to a column, and changing it changes no type and no query. Existing parts keep the old one until they are merged.

### 2. Deleted is not gone

What a table says and what the disk says are two different things. Files stay for a while, on purpose:

| What you did | When the space comes back |
|---|---|
| A merge or a mutation wrote a new part | The old part stays for `old_parts_lifetime` (8 minutes by default, 30 seconds in this lab) |
| `DROP TABLE t` | After 8 minutes. Until then, `UNDROP TABLE t` brings it back |
| `DROP TABLE t SYNC` | At once, and for good |
| `ALTER TABLE t FREEZE` was run some day | Never by itself. The snapshot in `shadow/` is made of hard links: it costs nothing at first, and holds the files when the table lets go of them |
| Parts in `detached/` | Never by itself. No query sees them, and `system.parts` does not either |

So when a disk is full, ask the tables (`system.parts`), and then ask the disk (`system.disks`, `du`). The difference is what you have to find.

![A timeline of a table and a snapshot of it. After the table is dropped, the snapshot still holds the files and the space does not come back.](../figures/l10-snapshot.svg)

1. `FREEZE` makes hard links. The files are on the disk once, and have two names.
2. The table is dropped and gives up its name for them.
3. The snapshot still has the other name. The space does not come back.

### 3. A TTL is a promise to delete

`TTL event_time + INTERVAL 30 DAY` deletes rows. There is no question, no backup, and no log that anybody reads. Read it as a DELETE statement, and review it as one: which rows does it match that you did not think of?

A TTL can have a condition (`DELETE WHERE ...`), move parts to a cheaper disk (`TO VOLUME`), or compress them harder (`RECOMPRESS`).

It works during merges, and ClickHouse starts a merge for it every 4 hours at most (`merge_with_ttl_timeout`). Expired rows are therefore still visible for a while.

### 4. A full disk cannot tidy itself up

Merging, mutating, and copying all write a new part *before* the old one goes. With no space left, each of them is refused, and a `DELETE` just waits in the list of mutations. You need a first piece of room that costs nothing to make. Know which one it is before you need it.

![A disk with room for a new part beside the old ones, and a full disk where a merge is refused.](../figures/l10-full-disk.svg)

1. The new part is written first. The old ones go afterwards.
2. On a full disk there is no room for the new part, so the old ones stay, too.

## Quests

`quest show` is the brief for each quest: the traffic, the steps, where the code is, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L10-1 What takes the space

Write your prediction in `NOTES.md` under **L10-1 Prediction** first. Then store a million times twice, one per second, with and without a codec:

```bash
quest sql -q "
  CREATE TABLE default.clock (plain DateTime64(3), delta DateTime64(3) CODEC(Delta, LZ4))
  ENGINE = MergeTree ORDER BY plain;
  INSERT INTO default.clock
    SELECT toDateTime64('2026-11-01 00:00:00', 3) + number AS t, t FROM numbers(1000000);"
quest sql -q "
  SELECT name, data_uncompressed_bytes / 1000000 AS bytes_in_memory, data_compressed_bytes / 1000000 AS bytes_on_disk
  FROM system.columns WHERE database = 'default' AND table = 'clock' FORMAT PrettyCompact"
```

Now drop the table, look for what is left of it, and change your mind:

```bash
quest sql -q "DROP TABLE default.clock"
quest sql -q "SELECT table, now(), table_dropped_time FROM system.dropped_tables WHERE table = 'clock' FORMAT PrettyCompact"
quest sql -q "UNDROP TABLE default.clock"
quest sql -q "SELECT count() FROM default.clock"
quest sql -q "DROP TABLE default.clock SYNC"
quest sql -q "SELECT count() FROM system.dropped_tables WHERE table = 'clock'"
```

Write **L10-1 Observation**, then run `quest check L10-1`.

### 🔵 L10-2 Half the disk, all the purchases

The check inserts 60 days of events and prints what each column takes. Then it lets ClickHouse apply your TTL, and counts what is left. Your filled table stays until the next check, so you can look at neighbouring values yourself:

```bash
quest sql -q "SELECT event_id, player_id, event_time FROM studio.game_events LIMIT 5"
```

### 💀 L10-3 No space left

The events live on a small disk of their own, called `small`. quest fills it, and runs your runbook when the first INSERT is refused. When a check did not pass, the server stays as your runbook left it: a crime scene you can walk through.

```bash
quest sql -q "SELECT name, formatReadableSize(free_space) FROM system.disks"
quest sql -q "SELECT name, comment FROM system.tables WHERE database = 'studio'"
quest sql -q "SELECT command, is_done, latest_fail_reason FROM system.mutations WHERE database = 'studio'"
du -sh .quest/server/small/*
```

`system.disks` may show a little more or less than nothing by then: quest holds the disk at its size only while the check runs.

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

**What we chose in L10-2:** `CODEC(Delta, ZSTD)` for the time, `ZSTD` for the two long texts, and `TTL ... DELETE WHERE event_type != 'purchase'`.

What 3 million events take, before anything expires (26.8.74):

| Table | MB |
|---|---|
| No codecs, sorted by time (the starter) | 52.5: `player_id` 16.4, `event_time` 15.1, `event_id` 12.5 |
| `Delta, ZSTD` on the time only | 38.7: the time is now almost free |
| `ZSTD` on all three | 26.8 |
| `ZSTD` on the texts, `Delta, ZSTD` on the time (our choice) | 22.3 |
| The same codecs, `ORDER BY (event_type, event_time)` | 26.6: the revenue chart of L3 reads less, and neighbours are less alike |

| Option for old rows | What it costs | When it is the right choice |
|---|---|---|
| TTL with a condition (our choice) | Parts are written again to leave rows out | What may go and what must stay are in one table |
| Partitions by time, and `DROP PARTITION` or `ttl_only_drop_parts` | Nothing: whole parts go | Everything of a month may go together. Often reached with a table of its own for what stays |
| `TO VOLUME` a cheaper disk or object storage | Slower queries on old data | It must stay, and is rarely read |

**The order in L10-3** is the answer: drop what nobody needs (`debug_log`, with `SYNC`), copy the purchases, drop the old partitions, let go of the snapshot. What each shortcut did:

| Shortcut | What happened |
|---|---|
| `DELETE` the old events | The mutation waits for space that never comes. INSERTs stay refused |
| `TRUNCATE` instead of `DROP ... SYNC` | Refused: it writes an empty part first |
| `DROP TABLE debug_log` without `SYNC` | Nothing is free for 8 minutes, so the copy is refused |
| Drop the partitions first | Room at once, and 450,255 purchases are gone |
| Forget the snapshot | The tables shrink by half, and the disk by almost nothing: 17 MB free instead of 70 |

**How large should a disk be?** Data per day × days to keep, plus a third to a half for merges, mutations, and a bad week. ClickHouse needs room to work, and a page at 80% (L9) leaves time to act.

## Official docs

- [Compression in ClickHouse](https://clickhouse.com/docs/guides/clickhouse/data-modelling/compression/compression-in-clickhouse)
- [Column codecs](https://clickhouse.com/docs/reference/statements/create/table)
- [Manage data with TTL](https://clickhouse.com/docs/concepts/features/operations/delete/ttl)
- [Partitions and parts: DROP, FREEZE, UNFREEZE](https://clickhouse.com/docs/reference/statements/alter/partition)
- [UNDROP TABLE](https://clickhouse.com/docs/reference/statements/undrop)
- [system.disks](https://clickhouse.com/docs/reference/system-tables/disks), [system.parts_columns](https://clickhouse.com/docs/reference/system-tables/parts_columns)
