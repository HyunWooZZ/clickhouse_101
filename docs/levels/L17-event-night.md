# L17 · Event Night

> 📖 Read first, in the ClickHouse docs: [Sizing and hardware recommendations](https://clickhouse.com/docs/guides/oss/best-practices/sizing-and-hardware-recommendations)<br>
> 🎯 Quests: [L17-1](../quests/L17-1.md) 🟢 · [L17-2](../quests/L17-2.md) 🔵 · [L17-3](../quests/L17-3.md) 💀 · [L17-4](../quests/L17-4.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

It is the last evening of the season. Five thousand people sit in the hall, many more play at home, and on the wall there is one number: how much has been bought today. You have met every failure of tonight before, each on an evening of its own. Tonight they come together, and you will be at home. So everything you can do, you do beforehand: first a design, on paper, and then the scripts that run while you look for your glasses.

This level uses the cluster of L6, and ideas from nearly every level before it. When a section names a level, that is the place to look things up.

## What the studio needs

| | |
|---|---|
| The season | 90 days. Every event is kept until its end |
| A day | 500 million events, which is about 5,800 a second on average |
| The peak | 20,000 events a second, for two hours every evening |
| Late events | 1 in 100 comes one to three days late, from a phone that was offline |
| The loader | Sends a batch when it has 10,000 events, or after a second. Without an OK, it sends the same batch to the next server |
| The wall | Asks all evening how many purchases there were today, and for how much money |
| The promise | No event is lost, also when a server is gone with its disk. The wall may be without news for 20 seconds at most |
| The hardware | Three servers with a disk of 2,000 GB each. There is no fourth |

## Core ideas

### 1. Work it out before you build it

A design is a handful of numbers, and a reason for each choice. Work the numbers out **before** you measure. A number that you wrote down teaches you something when it turns out wrong. "It should fit" never turns out wrong, until the disk is full.

| Question | How to work it out |
|---|---|
| How large is everything, once? | Events a day × days × bytes per event, on disk and merged |
| How much of that is on one server? | It depends on what a server holds: a part of the rows, or all of them |
| How many parts do INSERTs make in an hour? | INSERTs an hour × the partitions that one INSERT touches. Each gets a part of its own (L2) |

The bytes per event are the one number that you cannot work out. Measure them on a sample of real events, sorted and compressed as in the real table. A line of JSON tells you next to nothing about them.

How exact is exact enough? Ask what you would do differently. Nobody buys another disk because of 10%. If the estimate is wrong by half, the whole design may be another one. In this level, 30% is close enough.

### 2. What people forget to count

Each of these is easy to leave out, and changes the answer:

| Often forgotten | Ask |
|---|---|
| The copies | If three servers have a copy, how much does each of them hold? |
| The peak | Which of your numbers are about space, and which about speed? An average evening has no eight o'clock |
| The stragglers | Do all events of a batch belong to the same day? |
| The column that stays large | A codec finds patterns (L10). Which column has none? |
| What belongs to the table | Projections (L3) and tables that views fill (L5) are on the same disk |
| Room to work | Merges write the new part before the old ones go (L10) |

### 3. Three servers: copies or shards?

Copies protect, and shards make room (L7). With three servers you can have three copies of everything, or three thirds of everything. Both at once takes more machines: two shards with two copies each are four servers.

So "can we shard?" is the wrong question. Of course you can. Ask instead what the promise needs, and then whether **one server can hold the data and answer the questions**. Both have a number. If one server can do it, a second shard only gives you more ways to fail. If it cannot, you need more servers, and it is good to know that before the season.

ClickHouse's own [recommendations](https://clickhouse.com/docs/guides/oss/best-practices/sizing-and-hardware-recommendations) go the same way: at least three copies of each shard, and larger servers before more shards, because ClickHouse does not shard, or shard again, by itself.

### 4. A runbook meets more than its own failure

You have tested each of your scripts, and each worked. It worked in a world in which everything else was fine. Go through a script line by line and ask what it takes for granted:

- Is the server there that this line talks to? And what does the script do if it is not? With `set -e`, it ends at the first line that fails.
- Does this statement wait for somebody? `ON CLUSTER` waits for every server of the cluster, 180 seconds by default (L8). The others have done their part long before.
- Is the name still free, in the database and in Keeper (L6, L13)?
- What does this machine *not* have? What was only on the disk that is gone?

Then ask about yourself. You are one person, so the second runbook starts when the first is through.

### 5. A server that answers is asked

The program behind the wall asks one server after another, and shows what it gets. A load balancer does the same. Neither of them knows whether a server is *ready*. They only know that it answers (L8).

A new server goes through several states: it is up; it has accounts; it has a table; it has all the rows of the table. You decide in which order. For each state, ask what the wall sees when it comes by. An error is honest: the program tries the next server. A number is always believed.

![A wall that asks servers. After an error it asks the next one and shows a right number; a number is shown as it is, complete or not.](../figures/l17-ready.svg)

1. An error is honest. The wall asks the next server and shows its number.
2. A number looks like any other number. The wall cannot know whether the server has all the rows.
3. So it shows whatever it got.

## Quests

`quest show` is the brief for each quest: the traffic, the steps, where the code is, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L17-1 A million events on the scale

Write your prediction in `NOTES.md` under **L17-1 Prediction** first. Then make a sample of what the game will send. `sample.sql` says how:

```bash
quest up
quest sql --queries-file levels/L17-event-night/sample.sql
quest sql -q "SELECT * FROM default.sample LIMIT 2 FORMAT JSONEachRow"
quest sql -q "SELECT round(avg(length(formatRow('JSONEachRow', *)))) AS bytes_as_json FROM default.sample"
```

What does an event weigh in ClickHouse, and which column weighs most?

```bash
quest sql -q "
  SELECT name, type, round(data_compressed_bytes / 1000000, 1) AS bytes_per_event
  FROM system.columns WHERE database = 'default' AND table = 'sample'
  ORDER BY bytes_per_event DESC FORMAT PrettyCompact"
quest sql -q "
  SELECT round(sum(bytes_on_disk) / sum(rows), 1) AS bytes_per_event
  FROM system.parts WHERE active AND database = 'default' AND table = 'sample'"
```

Try stronger codecs on the largest one:

```bash
quest sql -q "
  CREATE TABLE default.ids (lz4 String, zstd String CODEC(ZSTD), zstd_22 String CODEC(ZSTD(22)))
  ENGINE = MergeTree ORDER BY tuple();
  INSERT INTO default.ids SELECT event_id, event_id, event_id FROM default.sample;"
quest sql -q "
  SELECT name, round(data_compressed_bytes / 1000000, 1) AS bytes_per_event
  FROM system.columns WHERE database = 'default' AND table = 'ids' FORMAT PrettyCompact"
```

An `event_id` is 32 random digits from `0` to `f`, and some dashes. How many bytes of information is that? Can a better codec go below?

Last, look into one batch of the evening. Which days are in it?

```bash
quest sql -q "
  SELECT toDate(event_time) AS day, count() AS events
  FROM default.one_batch GROUP BY day ORDER BY day FORMAT PrettyCompact"
quest sql -q "DROP VIEW default.game; DROP TABLE default.sample SYNC; DROP TABLE default.one_batch SYNC; DROP TABLE default.ids SYNC"
```

Now take a pencil. What would the season take in a table like this one, and on how many disks would it fit? Write **L17-1 Observation**, then run `quest check L17-1`.

### 🔵 L17-2 The design, and what it is worth

`design.yaml` is the document, and `schema.sql` is the table that belongs to it. quest starts three servers in the layout you wrote down, under the name `ON CLUSTER night`. Each server knows its own `{shard}` and `{replica}`. Then quest inserts three million events of five days, merges them, asks the question of the wall, and plays ten seconds of the peak. This is the question:

```sql
SELECT count(), sum(amount) FROM studio.game_events
WHERE event_type = 'purchase' AND event_time >= '2026-12-28 00:00:00'
```

| Your number | What quest compares it with |
|---|---|
| `bytes_per_event` | The size on disk after merging, of one copy, with everything in the database |
| `disk_gb_per_server` | The same, for 45 billion events, on the server that holds most |
| `parts_per_hour` | The parts that INSERTs made in ten seconds of the peak, times 360 |

Change the numbers in `design.yaml` when you change the table. It is no shame to be wrong the first time, so write your first estimates into `NOTES.md` before you check. After a check the cluster stays up:

```bash
quest sql --server 1 -q "
  SELECT name, type, compression_codec, formatReadableSize(data_compressed_bytes) AS on_disk
  FROM system.columns WHERE database = 'studio' AND table = 'game_events'
  ORDER BY data_compressed_bytes DESC FORMAT PrettyCompact"
quest sql --server 1 -q "SELECT partition, count() AS parts, sum(rows) FROM system.parts WHERE active AND database = 'studio' GROUP BY partition ORDER BY partition"
```

### 💀 L17-3 Event Night

quest builds your design, runs `people.sql` on every server, fills in the events of the afternoon, and makes a backup called `evening`. Then the night begins, and it is the same every time:

| When | What happens | What you have prepared |
|---|---|---|
| After 5 seconds | Server 1 says OK to a batch, and dies. Its disk is gone | `insert.sql` |
| A few seconds later | The loader loses an OK, and will send that batch again. In the same moment, a colleague runs `DROP TABLE studio.game_events ON CLUSTER night`. The wall gets no answer, and you are paged | `undo.sh`, 45 seconds |
| About 30 seconds after the beginning, or when `undo.sh` is through | A new server 1 is up. It has our config files, an empty database `studio`, and a slow link | `replace.sh`, 60 seconds |

The wall asks all servers in turn, all the time, and so does the loader. In the end, every server has to answer everybody.

After a check the cluster stays as the night left it. To practise by hand, let a check run, and then break things yourself:

```bash
quest down --server 1
rm -r .quest/cluster/server1/data .quest/cluster/server1/access
quest sql --server 2 --distributed_ddl_task_timeout 0 -q "DROP TABLE studio.game_events ON CLUSTER night"
bash levels/L17-event-night/undo.sh
quest up --server 1
quest sql --server 1 -q "CREATE DATABASE studio"
bash levels/L17-event-night/replace.sh
for n in 1 2 3; do quest sql --server $n --user wall --password studio -q "SELECT count() FROM studio.game_events"; done
```

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

**What we chose in L17-2:** one shard with three copies, `event_id` as `UUID`, `ZSTD` for the player, `Delta, ZSTD` for the time, partitions by month, `ORDER BY (event_type, event_time)`.

The promise decides first. No event may go with a disk, so there are at least two copies. The wall may wait for 20 seconds, so INSERTs have to go on while a server is away, and with two copies there is only one left. That makes three. No server is left for a second shard, so one server has to hold it all. What an event weighs decides whether that works (26.8.74, three million events):

| Table | Bytes per event | A season on one server | Of the disk |
|---|---|---|---|
| The starter's: all texts, no codecs | 49.6 | 2,230 GB | 111% |
| The same, with `UUID` for the `event_id` | 29.5 | 1,330 GB | 66% |
| `ZSTD` on the texts, `Delta, ZSTD` on the time, no `UUID` | 25.5 | 1,150 GB | 57% |
| Both (our choice) | 22.7 | 1,020 GB | 51% |
| Ours, `ORDER BY event_time` | 22.4 | 1,010 GB | 50%. The wall reads 518,000 rows instead of 84,000 |
| Ours, `ORDER BY (player_id, event_time)` | 23.3 | 1,050 GB | 52%. The wall reads all 3,000,000 rows |
| Ours, with the projection for players from L3 | 49.4 | 2,220 GB | 111% |

A random `event_id` has 16 bytes of information. As a text it takes 36 bytes, and `ZSTD` brings that to 18.8. As a `UUID` it takes 16, and no codec makes it less. It is still 70% of the table. If nobody ever looks for a single event, ask whether you need it at all.

The first design was not wrong in its arithmetic. 45 billion events with 93 bytes do not fit on one disk. But the 93 was half of a line of JSON, and "ClickHouse makes it half" is what people say, not what somebody measured.

**What the estimates forgot:**

| Written down | Measured | What was forgotten |
|---|---|---|
| 345 GB on each server, a third of 1,035 | 1,020 | Copies do not share the work of holding the data. Each is a whole one |
| 3,600 parts an hour, a batch a second | 7,200 | At the peak, 10,000 events are there after half a second |
| 7,200 parts an hour, with partitions by day | 28,800 | Every batch has events of four days, so it becomes four parts |

Partitions by day are a right choice all the same, if you want to drop single days. But merges then have four times as many parts to deal with, and three of four are tiny. That is a number to know before the night, and to watch with the pager (L9).

**And the speed?** In our runs, three million events were on every copy after two to six seconds, with the three servers on one small machine. That is at least 500,000 a second. The peak has 20,000. So neither the disk nor the speed asks for a second shard.

**When would we shard?** 70% of a disk holds 61 billion of these events, or 123 days. A longer season, or twice the players, and one server is too small. Then we would not cut the copies. We would ask for three more servers: two shards with three copies each.

| Layout for three servers | What it is good for |
|---|---|
| 1 shard, 3 copies (our choice) | Everything is on every server. One may be away, and nothing stops |
| 1 shard, 2 copies | Passes L17-2: no event is on one disk only. The third server is free for Keeper, backups, or a rehearsal. While one of the two is away, an INSERT that wants two copies has to wait |
| 3 shards, 1 copy | Data that somebody can send again, and that does not fit otherwise |
| 3 shards, 2 copies, two pieces on each server | Possible, and known as circular replication. Each server then belongs to two shards, so each failure hits both. We have not built it here |

**What we chose in L17-3:** `insert_quorum = 2`; an `undo.sh` that runs `UNDROP TABLE` on each server alone and does not mind if one is gone; and a `replace.sh` that makes Keeper forget the old copy, creates the table, waits for the rows, and creates the accounts **last**.

What each shortcut did:

| Shortcut | What happened |
|---|---|
| No quorum | 500 events are gone: the batch that server 1 had said OK to, and nobody else had |
| Two copies, and a quorum of two | Nobody could insert until the new server came, so the wall had no news for at least 34 seconds. In seven of eight nights it was worse: server 2 stored one batch and found no second copy for it, and from then on every try to send it again got `Unknown quorum status`, also when both servers were there. About 40,000 events were still waiting at the end of the night |
| `UNDROP ... ON CLUSTER`, sent to server 1 as in every guide | There is no server 1. The table stays gone, and `replace.sh` fails as well, because it asks a healthy server for a table that nobody has |
| The same, sent to server 2 | The table was back at once, and then the command waited for server 1. After 45 seconds quest stopped it. The new server had been ready for half a minute, and nobody had time for it. `--distributed_ddl_task_timeout 2` helps, in a script that goes on after the error |
| `RESTORE` from the backup of the evening | Refused: `REPLICA_ALREADY_EXISTS`. A table that was dropped without `SYNC` still has its replicas in Keeper. With `ON CLUSTER`, the command was still waiting for server 1 after 40 seconds, and had restored nothing. Even if it worked, the events since the backup would be missing |
| Create the table again, so that the loader can go on | With a path of your own, the same refusal. With `ReplicatedMergeTree` without arguments it works, and that is worse: the wall showed 0 purchases instead of 77,000, and `UNDROP` is refused while the name is taken |
| Accounts first on the new server | The wall logged in, found a table that was still being copied, and showed 0 purchases instead of 81,000 |
| No accounts on the new server | Every event is there, and nobody can log in. Accounts made with SQL were on the disk that is gone, and the limit on the analyst's memory (L11) with them. Nobody notices until the next server dies |
| `ReplicatedMergeTree` without arguments, and `schema.sql` again on the new server | Everything says OK. The path in Keeper contains the table's UUID, and `CREATE TABLE IF NOT EXISTS ... ON CLUSTER` made a new UUID. So server 1 has a table of its own, with no other copy: `SYSTEM SYNC REPLICA` is through at once, and the table is empty |

**The path in Keeper** is worth a decision. If you write it yourself, the same `CREATE TABLE` finds the other copies on any day. If you leave it to ClickHouse, the new server needs the UUID of the old table:

```sql
SHOW CREATE TABLE studio.game_events SETTINGS show_table_uuid_in_table_create_query_if_not_nil = 1
```

Without the setting, the statement you get is refused on the new server (`Macro 'uuid' in engine arguments is only supported when the UUID is explicitly specified`). One more way out is a [`Replicated` database](https://clickhouse.com/docs/reference/engines/database-engines/replicated): a new server joins the database, and gets its tables by itself. We have not tried that for this night.

**Why was the batch not stored twice?** The loader sent it before the `DROP`, and again after the `UNDROP`. The memory of earlier INSERTs is in Keeper, next to the table (L6), and `UNDROP` brings back both. A table that is made anew has no memory.

**`UNDROP` waits for old queries.** An INSERT that is still waiting for its quorum keeps the dropped table in use. We dropped a table under such an INSERT, and `UNDROP` came back only when the INSERT was over: after 3 seconds with `insert_quorum_timeout = 5000`, and otherwise when we ended it with `KILL QUERY`. The default is ten minutes. quest's loader sets it to 7 seconds, a little less than it waits itself. If your `UNDROP` hangs, look into `system.processes`.

**The accounts as a door** are a trick that this night allows. In real life, use what decides who gets asked: take the server out of the load balancer, and put it back when `SYSTEM SYNC REPLICA` is through. Then the accounts need not be on one disk either. ClickHouse can keep them [in Keeper](https://clickhouse.com/docs/reference/settings/server-settings/settings/user) (`user_directories` with `replicated`), and a new server has them from the start. We have not tried that either.

**And the colleague?** A new server that says "Replica already exists" is a sign that something in Keeper is left over (L6). The answer is `SYSTEM DROP REPLICA`, for one copy, and not `DROP TABLE`, for all of them. Give the right to drop tables to few people (L14), and give the others a runbook.

**What this night leaves out.** An analyst who takes the memory ([L11](L11-the-query-that-ate-the-server.md)), a full disk (L10), a stuck mutation (L12), and a `DELETE` that no `UNDROP` brings back (L13) could all come on the same evening. You cannot rehearse every pair. What you can do is to write next to each line of a runbook what it needs to be true, and to rehearse each runbook once with a server missing.

## Official docs

- [Sizing and hardware recommendations](https://clickhouse.com/docs/guides/oss/best-practices/sizing-and-hardware-recommendations)
- [Table shards and replicas](https://clickhouse.com/docs/guides/oss/deployment-and-scaling/shards), and [an example with both](https://clickhouse.com/docs/guides/oss/deployment-and-scaling/examples/2-shards-2-replicas)
- [Selecting data types](https://clickhouse.com/docs/concepts/best-practices/select-data-type)
- [Table partitions](https://clickhouse.com/docs/concepts/core-concepts/partitions)
- [Data replication](https://clickhouse.com/docs/reference/engines/table-engines/mergetree-family/replication), with the recovery after a complete data loss
- [UNDROP TABLE](https://clickhouse.com/docs/reference/statements/undrop)
- [ON CLUSTER](https://clickhouse.com/docs/reference/statements/distributed-ddl)
- [insert_quorum](https://clickhouse.com/docs/reference/settings/session-settings/insert-quorum)
- [SYSTEM statements](https://clickhouse.com/docs/reference/statements/system), such as `SYSTEM DROP REPLICA` and `SYSTEM SYNC REPLICA`
