# L8 · Changing the Wings in Flight

> 📖 Read first, in the ClickHouse docs: [ON CLUSTER](https://clickhouse.com/docs/reference/statements/distributed-ddl)<br>
> 🎯 Quests: [L8-1](../quests/L8-1.md) 🟢 · [L8-2](../quests/L8-2.md) 🔵 · [L8-3](../quests/L8-3.md) 💀 · [L8-4](../quests/L8-4.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

The cluster has copies (L6) and shards (L7), and it works. Now it has to change: a new column, a new setting, a new server. Nobody will give you a night without players for it. The previous owner left two runbooks that did the job once, and both times somebody asked the next morning what had been wrong with the numbers.

## The lab in this level

The same three servers. L8-1 and L8-2 use them as three copies (`ON CLUSTER studio`, as in L6), and L8-3 as shards. In L8-2 and L8-3 quest runs your runbook **in the middle of the traffic**: a loader sends a batch a second, and a dashboard asks all the time. Every check starts with three empty disks.

In both runs quest makes the slow things slow on purpose, so that a mistake shows on every machine. In L8-2 a server that comes back fetches nothing for the first seconds. In L8-3 each query of your runbook may read 100,000 rows a second.

## Core ideas

### 1. ON CLUSTER leaves a note

`ON CLUSTER` writes the statement into a queue in Keeper. Every server reads the queue and runs the statement itself. Then the server you asked waits until all of them are done, for 180 seconds by default (`distributed_ddl_task_timeout`).

If one is away, you get an error in the end, and the error is only about the **waiting**. The other servers have done it long ago, and the one that is away will do it when it comes back. Look before you decide anything: `system.distributed_ddl_queue` has a line for every statement and every server.

![A timeline of a statement with ON CLUSTER while server 3 is away. Two servers run it at once, the waiting ends in an error, and server 3 runs it when it is back.](../figures/l8-note.svg)

1. Your statement goes into the queue in Keeper.
2. Servers 1 and 2 read it and run it.
3. Server 3 is away. After 180 seconds the waiting ends in an error.
4. Server 3 comes back, finds the note, and runs the statement.

So a statement in a script should be one that may run twice: `ADD COLUMN IF NOT EXISTS`, `CREATE TABLE IF NOT EXISTS`. Then "run it again" is always a safe answer. And the note does not wait for ever: a server that is away for longer than a week by default has missed it (`task_max_lifetime`).

An `ALTER` on a **replicated** table also works without `ON CLUSTER`. It goes into the table's own log in Keeper, like an INSERT, and reaches the copies that way. `ON CLUSTER` is what you need for `CREATE`, and for tables that are not replicated.

### 2. Old and new writers at the same time

Programs do not all restart in the same second as the table changes. For some time, old writers meet the new table, and maybe new writers the old one:

| Who writes | What happens |
|---|---|
| Old writer, new table, names its columns | Fine. The new column gets its default |
| Old writer, new table, `INSERT INTO t VALUES (...)` | An error: a value is missing |
| New writer, old table, names its columns | An error: no such column |
| New writer, old table, `FORMAT JSONEachRow` | **OK, and the new field is gone.** `input_format_skip_unknown_fields` is on by default in 26.8 |
| Old writer, a column was renamed | An error: no such column |

Only the fourth is dangerous, because nobody hears about it. The way out is an order: first the table, on every server, and then the writers. To take a column away, the other way round.

### 3. Which settings need a restart?

Many do not. ClickHouse reads its config files again by itself when they change, or when you say `SYSTEM RELOAD CONFIG`. Whether that is enough is in a column of `system.server_settings`:

```sql
SELECT name, value, changeable_without_restart
FROM system.server_settings WHERE name LIKE '%fetches%'
```

Mind the column `value`. It says what is **in the file**, not what the server works with.

### 4. Up is not ready

A server that is back answers `SELECT 1` within a second or so. At that moment it may lack everything the others took while it was away. It knows what it lacks: that is its replication queue, in `system.replicas`. Until the queue is empty, the server is no second copy for an INSERT with `insert_quorum = 2`, and it gives old answers.

So a rolling restart has two rules. One server at a time. And a server that has not caught up still counts as away.

![A timeline of a restart. Server 1 answers but still fetches rows when server 2 is stopped, so only server 3 has all of them for a while.](../figures/l8-ready.svg)

1. Server 1 is restarted.
2. It answers `SELECT 1`, and still fetches what it has missed.
3. Server 2 is stopped now. Only server 3 has all the rows.
4. The queue of server 1 is empty. This was the moment to wait for.

Its Keeper counts as well. Two of three have to be there, and if the one that leads the Keepers stops, the others need some seconds to elect a new one. Until then nobody can insert.

### 5. A new shard stays empty

A distributed table is a rule: the remainder of the key divided by the number of shards. With a third shard the rule is another one from the next row on. Nobody moves the rows that are there. They stay on the first two servers, which are as full as before, and a player's old and new rows are now on different servers.

![Two shards, and then three. The old rows stay on the first two servers, and Fox's new rows go to the third.](../figures/l8-new-shard.svg)

1. The new shard takes a part of the new rows only. The old servers keep what they have.
2. By the new rule, Fox belongs to server 3. The older rows are still on server 2.

ClickHouse has [no automatic rebalancing](https://clickhouse.com/docs/guides/oss/deployment-and-scaling/scaling-clusters). Moving rows is your work, and it comes with a question that a single server never asks: a row that moves from one server to another is, for a moment, in both places or in neither. There is no transaction over two servers that hides it.

### 6. Between two layouts

A layout is a set of local tables plus the distributed table over them. What people use is only the **name** of the distributed table, and [`EXCHANGE TABLES`](https://clickhouse.com/docs/reference/statements/exchange) lets two tables on a server change names in one step.

One more thing is on its way while you change: batches. The loader sends a batch again when it hears no answer, and each shard recognizes the part that it had before (L7). That works because the same batch is split in the same way. With another number of shards it is split in another way, and no shard has seen that part before.

Ask of every step: what does a reader see just before it, and just after it? And what about a batch that is sent before it, and again after it?

## Quests

`quest show` is the brief for each quest: the traffic, the steps, where the code is, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L8-1 A note for whoever is away

Write your prediction in `NOTES.md` under **L8-1 Prediction** first. Then create a replicated table, and stop server 3:

```bash
quest up --cluster
quest sql --server 1 -q "
  CREATE TABLE default.notes ON CLUSTER studio (id UInt64)
  ENGINE = ReplicatedMergeTree('/clickhouse/tables/{shard}/notes', '{replica}') ORDER BY id"
quest sql --server 1 -q "INSERT INTO default.notes (id) VALUES (1)"
quest down --server 3
sleep 10
```

The pause is for the Keepers: if server 3 led them, the other two need some seconds to elect a new one, and until then no `ON CLUSTER` works.

Add a column on all three servers. The setting makes the command wait for 5 seconds instead of 180:

```bash
quest sql --server 1 --distributed_ddl_task_timeout 5 -q "
  ALTER TABLE default.notes ON CLUSTER studio
  ADD COLUMN IF NOT EXISTS author String DEFAULT 'unknown'" || echo "it gave up waiting"
quest sql --server 1 -q "
  SELECT port, status, query FROM system.distributed_ddl_queue
  WHERE query LIKE 'ALTER%' ORDER BY port FORMAT PrettyCompact"
```

Now three writers. The first is an old one, the second knows the new column, and the third is ahead of its time:

```bash
quest sql --server 1 -q "INSERT INTO default.notes (id) VALUES (2)"
quest sql --server 2 -q "INSERT INTO default.notes (id, author) VALUES (3, 'mina')"
echo '{"id": 4, "author": "jun", "mood": "happy"}' |
  quest sql --server 1 -q "INSERT INTO default.notes FORMAT JSONEachRow"
```

Let server 3 come back, and ask it for the table and the queue:

```bash
quest up --server 3
sleep 5
quest sql --server 3 -q "SELECT * FROM default.notes ORDER BY id FORMAT PrettyCompact"
quest sql --server 3 -q "
  SELECT port, status FROM system.distributed_ddl_queue
  WHERE query LIKE 'ALTER%' ORDER BY port FORMAT PrettyCompact"
```

Write **L8-1 Observation**, then run `quest check L8-1`. Clean up with `quest sql --server 1 -q "DROP TABLE default.notes ON CLUSTER studio"`.

### 🔵 L8-2 One at a time

The new setting is `max_replicated_fetches_network_bandwidth_for_server`. It waits in `.quest/cluster/server1/config.d/fetch-limit.xml`, and the same on the other two. While your runbook works, the check prints who is gone (🔻), who answers again (🔺), and who has caught up (💚). After a check the cluster keeps running, so you can try commands by hand:

```bash
quest sql --server 2 -q "
  SELECT is_readonly, queue_size, absolute_delay, active_replicas
  FROM system.replicas WHERE table = 'game_events' FORMAT Vertical"
```

### 💀 L8-3 The third shard

The two layouts have names in `remote_servers`: `two` is in use, and `three` is all three servers. `$LOADER` is the address of the loader's two buttons, and exists only during a check.

To practise with full tables and no hurry, put `exit` into the second line of `grow.sh` and run a check. It does not pass, and it leaves you the two shards as your runbook will find them, without the limit on reading. Then try your steps by hand, and look at what is where:

```bash
quest sql --server 1 -q "SELECT cluster, shard_num, port FROM system.clusters WHERE cluster IN ('two', 'three')"
quest sql --server 1 --format TSVRaw -q "SHOW CREATE TABLE studio.game_events"
for n in 1 2 3; do
  echo "server $n"
  quest sql --server $n -q "SELECT name, engine, total_rows FROM system.tables WHERE database = 'studio'"
done
```

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

**What we chose in L8-2:** one server at a time, and `SYSTEM SYNC REPLICA studio.game_events` on it before the next one goes. The command returns when the server has fetched all that it knew it lacked. A loop until `queue_size` in `system.replicas` is 0 does the same, and works for many tables at once.

| What people do between two servers | What happened in our lab (26.8.74) |
|---|---|
| Nothing: `quest up` has returned (the starter) | Server 1 was 3,000 events behind when server 2 went, so two were away |
| `sleep 3` | The same. Any fixed number is a guess about the slowest day of the year |
| Ask `/replicas_status`, the page for load balancers | It said `Ok.` with 3,000 events missing. Its limit is a delay of 300 seconds (`min_relative_delay_to_close`) |
| Restart all at once | It is over quickly, and for four seconds nobody answered |
| `SYSTEM RELOAD CONFIG` instead of a restart | `system.server_settings` showed the new limit, and nothing kept to it: 20 MB still came in 0.08 s. After a restart they took 3.7 s |

An INSERT waited for five to seven seconds when the server that led the Keepers stopped, and for one and a half at most when another one did. So take the leader last, and there is one election instead of up to three. Many clusters run Keeper on machines of its own, and then a restart of ClickHouse causes none.

**What we chose in L8-3:** a second set of tables over all three shards, next to the first. November is copied while everybody goes on. Then the loader stops, the rest is copied, `EXCHANGE TABLES` runs on servers 1 and 2, and the loader goes on. The loader waited for less than a second, and for two on a very busy machine.

What each shortcut did:

| Shortcut | What happened |
|---|---|
| Point the table at three shards, and that is all (the starter) | The fullest server still had 50.2% of the rows. Batches that were open were split in another way and stored twice: 4,000 rows in a few seconds |
| Move in place: copy a third to server 3, then delete it from the others | For a moment the dashboard counted a million events twice |
| Move in place, but delete first and attach the copy afterwards | For a moment it counted only 2,501,150 of 3,000,000 |
| A new layout, and no pause | About 5,000 rows twice. Each batch that was open went into the old tables, was copied, and came again |
| Pause first, then copy everything | Every number was right, and the loader waited 15 seconds, although each shard copied its own rows. Ten times the data, ten times the wait |
| Copy without `distributed_foreground_insert` | The INSERT was done, and between one and two million rows were still in a queue on server 1. quest makes the queue slow, but it is never empty at once |
| Switch on server 1 only | Each server missed what the other one took |
| New local tables without the deduplication window | Every batch after the switch counted twice |

| How to make room | What it costs | When it is the right choice |
|---|---|---|
| A new layout next to the old one (our choice) | Every row is copied, and both layouts need disk space for a while | The key or the number of shards changes for good, and old data matters |
| A view that forwards new rows into the new layout, and a copy of the old ones | More to think about: a row must not take both ways. We split them by time | The rows that arrive during the copy are too many to copy during a pause |
| Send more of the new rows to the new shard (a weight), and move nothing | Balance comes slowly, and the newest data is all in one place | Old rows expire anyway. The docs name it first |
| Move whole partitions by hand | Little work for the servers, and readers see them twice or not at all for a moment | Partitions that nobody asks for right now |

**When to drop the old tables?** Not in the runbook. Until you are sure of the new ones, the old ones are the fastest way back: exchange the names again. After that they are only full disks (L10).

**Changing columns with programs that write** goes in steps that are each harmless: add the new column, let the programs write both, fill the old rows, move the readers, stop writing the old column, drop it. A `RENAME COLUMN` does all of it at once, and every INSERT that names the old column fails from then on.

## Official docs

- [ON CLUSTER](https://clickhouse.com/docs/reference/statements/distributed-ddl), its [settings](https://clickhouse.com/docs/reference/settings/session-settings/distributed-ddl), and [system.distributed_ddl_queue](https://clickhouse.com/docs/reference/system-tables/distributed_ddl_queue)
- [Changing columns](https://clickhouse.com/docs/reference/statements/alter/column)
- [Configuration files and config.d](https://clickhouse.com/docs/concepts/features/configuration/server-config/configuration-files), and [system.server_settings](https://clickhouse.com/docs/reference/system-tables/server_settings)
- [SYSTEM statements](https://clickhouse.com/docs/reference/statements/system), such as `SYSTEM SYNC REPLICA`, and [system.replicas](https://clickhouse.com/docs/reference/system-tables/replicas)
- [Rebalancing data](https://clickhouse.com/docs/guides/oss/deployment-and-scaling/scaling-clusters)
- [EXCHANGE](https://clickhouse.com/docs/reference/statements/exchange)
