# L12 · Stuck

> 📖 Read first, in the ClickHouse docs: [Mutations](https://clickhouse.com/docs/reference/statements/alter#mutations)<br>
> 🎯 Quests: [L12-1](../quests/L12-1.md) 🟢 · [L12-2](../quests/L12-2.md) 🔵 · [L12-3](../quests/L12-3.md) 💀 · [L12-4](../quests/L12-4.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

A player writes to us: "You said my data was deleted. I can still see my purchases." We look at the log, and there it is: the `DELETE` ran three days ago, and ClickHouse said OK. Nothing crashed, no page came, every graph is green. Something is stuck, and has been for days.

## Core ideas

### 1. An ALTER that you do not wait for

`ALTER TABLE ... UPDATE` and `ALTER TABLE ... DELETE` are **mutations**. ClickHouse cannot change a part, so it writes each part again, in the background. The OK comes before that: it means "I wrote it on my list". The list is a table:

| Column of `system.mutations` | What it tells you |
|---|---|
| `command` | What somebody asked for |
| `is_done`, `parts_to_do` | Whether it is done, and how many parts are not |
| `latest_fail_reason` | Why the last try failed, if it did |

If a part cannot be written, ClickHouse tries again, with longer and longer pauses (up to 5 minutes). It never gives up, and it tells nobody.

`SETTINGS mutations_sync = 1` makes the statement wait and report the error. `2` waits for all replicas as well.

A mutation touches the parts that are there when it starts. Parts that come later are not its business.

### 2. One line behind the other

Mutations of a table run in the order in which they came. If the first one cannot finish a part, no later one gets to that part. We tried what else has to wait behind a stuck `UPDATE`:

![A timeline of an UPDATE that fails again and again. A DELETE behind it waits for ever, while INSERT and SELECT work.](../figures/l12-line.svg)

1. The UPDATE got its OK when it was put on the list. In the background it fails, and is tried again with longer and longer pauses.
2. The DELETE got its OK, too. It waits behind the first one.
3. Everything that people look at goes on working.

| Waits | Goes on |
|---|---|
| `ALTER TABLE ... DELETE` and `UPDATE` | `INSERT` and `SELECT` |
| `DELETE FROM` | `ADD COLUMN` |
| `DROP COLUMN`, `MODIFY COLUMN` to another type | |
| Merges of parts that are not equally far | |

A restart does not help: the list is on disk, or in Keeper for a replicated table.

`KILL MUTATION WHERE ...` takes mutations off the list. Its `WHERE` works on the columns of `system.mutations`, and a `KILL ... TEST` only shows what it would take. A kill is not an undo: parts that are written again stay as they are now.

### 3. Ask the rows before you change them

A mutation finds a bad value when it gets there. A `SELECT` with the same expression finds it before anything is written.

| Function | A text that is no number |
|---|---|
| `toUInt32` | An exception |
| `toUInt32OrZero` | `0`, and nobody hears about it |
| `toUInt32OrNull` | `NULL`, which you can search for |

### 4. A replica that Keeper forgot

A replicated table is **read-only** when its server cannot use the table's record in Keeper. It still answers a `SELECT`, with what it has. There are two very different reasons:

![Two read-only replicas. One waits for Keeper to come back; the other one is missing in Keeper's records and stays read-only.](../figures/l12-forgotten.svg)

1. Keeper has no majority. When it has one again, the replica goes on by itself.
2. Keeper works, and has no record of this replica. Waiting does not help.

| Reason | How it looks in `system.replicas` | What heals it |
|---|---|---|
| Keeper is away, or has no majority (L6) | `is_readonly = 1` and `is_session_expired = 1` | Keeper comes back, and nobody has to do anything |
| Keeper is there, and has no record of this replica | `is_readonly = 1`, and `zookeeper_exception` says "No node" | `SYSTEM RESTORE REPLICA`, and nothing else |

`SYSTEM RESTORE REPLICA` moves all parts of the table to `detached/`, writes the replica into Keeper again, and then takes part in replication like a new one. Look into `detached/` when it is through.

What a replica still has to do is in `system.replication_queue`: `type` (`GET_PART`, `MUTATE_PART`, `MERGE_PARTS`), `num_tries`, and `last_exception` or `postpone_reason`.

### 5. The directory nobody reads

When ClickHouse is not sure about a part, it does not delete it. It moves it to `detached/`, inside the directory of the table. No query reads that directory, and only `system.detached_parts` tells you about it. The column `reason`, which is also the start of the name, says why:

| `reason` | What happened |
|---|---|
| empty | Somebody ran `DETACH`, or a replica was restored |
| `noquorum` | An INSERT with `insert_quorum` did not get its second copy, and the servers gave the part up |
| `ignored` | An old part that a newer one had already replaced |
| `broken` | The files are damaged |

`ALTER TABLE ... ATTACH PART 'all_5_5_0'` puts a part back. Three things to know:

- It takes the plain name only. For `noquorum_all_5_5_0`, rename the directory first.
- Nobody compares the rows with the table. If they are there already, they are there twice afterwards.
- To the table it is a new part with a new number, as if you had inserted it a moment ago.

You can look into a part without touching the table: make a second table with the same columns and the same `ORDER BY`, copy the part's directory into *its* `detached/`, and attach it there.

## Quests

`quest show` is the brief for each quest: the traffic, the steps, where the code is, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L12-1 OK does not mean done

Write your prediction in `NOTES.md` under **L12-1 Prediction** first. Then make a table with one price that is no number, and start two mutations:

```bash
quest sql -q "
  CREATE TABLE default.prices (id UInt64, price String, amount UInt32) ENGINE = MergeTree ORDER BY id;
  INSERT INTO default.prices (id, price) VALUES (1, '500'), (2, '1,250');
  ALTER TABLE default.prices UPDATE amount = toUInt32(price) WHERE 1;
  ALTER TABLE default.prices DELETE WHERE id = 1;"
quest sql -q "SELECT * FROM default.prices"
```

OK twice, and nothing has changed. Ask the list:

```bash
quest sql -q "
  SELECT mutation_id, command, is_done, parts_to_do, left(latest_fail_reason, 150) AS reason
  FROM system.mutations WHERE table = 'prices' FORMAT Vertical"
```

Take the first one away, and look again:

```bash
quest sql -q "KILL MUTATION WHERE table = 'prices' AND command LIKE '%UPDATE%'"
sleep 2
quest sql -q "SELECT * FROM default.prices"
quest sql -q "SELECT command, is_done FROM system.mutations WHERE table = 'prices'"
```

Last, take a part out of the table and put it back:

```bash
quest sql -q "ALTER TABLE default.prices DETACH PARTITION ALL"
quest sql -q "SELECT count() FROM default.prices"
quest sql -q "SELECT name, reason, path FROM system.detached_parts WHERE table = 'prices' FORMAT Vertical"
quest sql -q "ALTER TABLE default.prices ATTACH PARTITION ALL"
quest sql -q "SELECT count() FROM default.prices"
quest sql -q "DROP TABLE default.prices SYNC"
```

Write **L12-1 Observation**, then run `quest check L12-1`.

### 🔵 L12-2 The deletion that never happened

The check makes 400,000 purchases in four parts, starts both mutations, and runs your runbook when they are stuck. The table stays as your runbook left it, so you can look around after a check:

```bash
quest sql -q "SELECT command, is_done, parts_to_do, left(latest_fail_reason, 150) AS reason FROM system.mutations WHERE database = 'studio' FORMAT Vertical"
quest sql -q "SELECT count() FROM studio.purchases WHERE player_id = 'p0000042'"
```

### 💀 L12-3 Three causes, one night

The first check plays the night and leaves you the three servers. Read before you repair. The same questions for each server:

```bash
for n in 1 2 3; do quest sql --server $n -q "SELECT getMacro('replica'), is_readonly, queue_size, zookeeper_exception FROM system.replicas FORMAT Vertical"; done
for n in 1 2 3; do quest sql --server $n -q "SELECT type, new_part_name, num_tries, left(last_exception, 150) AS error FROM system.replication_queue FORMAT Vertical"; done
for n in 1 2 3; do quest sql --server $n -q "SELECT name, reason, path FROM system.detached_parts WHERE database = 'studio'"; done
for n in 1 2 3; do quest sql --server $n -q "SELECT groupUniqArray(batch) FROM studio.purchases"; done
```

Try your repair by hand, one command at a time, and write down what worked. Every check starts the night again, so nothing you try can break it for good. The part names are the same every time, but the directory of the table is not: ask `system.detached_parts` for the `path`.

Do not be fooled by the pauses of section 1 when you repair by hand. If a mutation has failed for some minutes, its next try is minutes away, also after you took the cause away. `SYSTEM RESTART REPLICA studio.purchases` on each server ends the pause.

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

**What we chose in L12-2:** kill only the `UPDATE`, check with `toUInt32OrNull` that no price is left which our expression cannot read, and run the `UPDATE` again with `toUInt32(replaceAll(trimBoth(price), ',', ''))` and `mutations_sync = 1`.

What each shortcut did to 400,000 purchases (26.8.74):

| Shortcut | What happened |
|---|---|
| `OPTIMIZE TABLE ... FINAL` | Nothing, and no error either. With `optimize_throw_if_noop = 1` it says why: the parts "have different mutation version" |
| The right `UPDATE`, without a `KILL` | It is the third in the line now |
| `KILL MUTATION` for the whole table | The amounts are right, and 408 rows of the player are still there. Nobody will delete them, because nobody has the request any more |
| Kill the `UPDATE`, and stop there | The deletion is through, and 199,592 amounts are 0: the half that was not done |
| `toUInt32OrZero` | Finishes at once. Two purchases have the amount 0 |
| Only take out commas, as the error message suggests | The new `UPDATE` is stuck as well, at `' 980'` |
| `MODIFY COLUMN amount ... DEFAULT ...` and `MATERIALIZE COLUMN` | Still 199,592 wrong. The deletion had written these parts again, with zeros, and for a `DEFAULT` column [ClickHouse keeps what is stored](https://clickhouse.com/docs/reference/statements/alter/column#materialize-column) |

| Way to fill the column | What it costs | When it is the right choice |
|---|---|---|
| A new `UPDATE` (our choice) | Writes the column once | One time, on a table that is in use |
| A `MATERIALIZED` column and `MATERIALIZE COLUMN` | The same, and nobody can insert an amount any more | The amount always follows from the price |
| A new table, `INSERT ... SELECT`, `EXCHANGE TABLES` | Space for a copy, and rows that arrive meanwhile are missing | You change the sorting key anyway |

**What we chose in L12-3:** restore server 2, kill the poisoned `UPDATE`, look into every part in `detached/` with a table of its own, attach the two parts whose batch the table lacks, and only then run the `UPDATE` and the `DELETE` once more.

| Shortcut | What happened |
|---|---|
| `SYSTEM RESTART REPLICAS`, or restart the servers | Server 2 is still read-only: its record in Keeper does not come back by itself |
| Restore, kill, and repeat both mutations | Everything is green, and batches 21 and 23 are on no server |
| Drop the table on server 2, and create it again | Batch 23 is gone: the only copy was in the table you dropped |
| Attach everything in `detached/` | 54,882 purchases are there twice |
| Attach the right two parts last | 25 rows of the erased player are back. The parts are new to the table, so the `DELETE` before them does not touch them |

Two other ways were right as well: copy the missing batches with `INSERT INTO ... SELECT` from the table you looked with, or attach everything and remove the doubles with `OPTIMIZE ... FINAL DEDUPLICATE BY batch, purchase_id`. The last one is short, and it writes the whole table again.

**An empty queue does not mean that nothing is missing.** When server 2 was forgotten, servers 1 and 3 still wanted to fetch batch 23. No server that Keeper knew had it. So they gave up and put an *empty* part in its place, and the queue was clean. We found one line about it, in the server's log: "Part all_5_5_0 is lost forever". What showed the gap was the loader, which numbers its batches. Give your data something that you can count, before you need it.

**Where batch 21 got its false OK.** That one is a bug: [a quorum INSERT that is sent again can get an OK although no server keeps the rows](https://github.com/ClickHouse/ClickHouse/issues/136103). It was fixed in December 2026 for version 27.1, and 26.8.74 still has it. L6 explains what to do about it: after a second try, look whether the batch is there.

**Three things that cost us time:**

- `SYSTEM SYNC REPLICA` waits for the whole queue. Behind a stuck mutation that is for ever. `SYSTEM SYNC REPLICA ... LIGHTWEIGHT` does not wait for mutations.
- After a `KILL` on a replicated table, the pause before the next try goes on. The `UPDATE` had failed for two and a half minutes, and the `DELETE` behind it was done 130 seconds after the `KILL`. With `SYSTEM RESTART REPLICA` on each server it took one second. On a table without replication it went on at once.
- `KILL MUTATION` that matches nothing says nothing in 26.8. Try the `WHERE` in a `SELECT` on `system.mutations` first.

**How would we have noticed earlier?** A mutation that fails is no error to anybody. Alert (L9) on mutations that are not done and older than an hour, and on tables that are read-only.

## Official docs

- [Mutations](https://clickhouse.com/docs/reference/statements/alter#mutations), [KILL MUTATION](https://clickhouse.com/docs/reference/statements/kill)
- [system.mutations](https://clickhouse.com/docs/reference/system-tables/mutations), [system.replication_queue](https://clickhouse.com/docs/reference/system-tables/replication_queue), [system.replicas](https://clickhouse.com/docs/reference/system-tables/replicas), [system.detached_parts](https://clickhouse.com/docs/reference/system-tables/detached_parts)
- [SYSTEM RESTORE REPLICA](https://clickhouse.com/docs/reference/statements/system)
- [ATTACH PART and DETACH PART](https://clickhouse.com/docs/reference/statements/alter/partition)
- [Type conversion functions](https://clickhouse.com/docs/reference/functions/regular-functions/type-conversion-functions)
