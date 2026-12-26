# L6 · One Server Is Not Enough

> 📖 Read first, in the ClickHouse docs: [Data replication](https://clickhouse.com/docs/reference/engines/table-engines/mergetree-family/replication)<br>
> 🎯 Quests: [L6-1](../quests/L6-1.md) 🟢 · [L6-2](../quests/L6-2.md) 🔵 · [L6-3](../quests/L6-3.md) 💀 · [L6-4](../quests/L6-4.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

The settlement table lived on one server, until that server was down for an afternoon. Now there are three. The previous owner created the table on all of them, went on holiday, and finance reports a different revenue with every refresh.

## The lab from here on

Act 2 has a cluster: three servers on your machine, each with its own port, its own directory as its disk, and its own Keeper. It needs about 2 GB of free memory.

| Command | What it does |
|---|---|
| `quest up --cluster` | Starts all three servers |
| `quest sql --server 2` | Opens a SQL client on server 2 |
| `quest down --server 2`, `quest up --server 2` | Stops one server, and starts it again |
| `quest down` | Stops everything |

The cluster is called `studio` in `ON CLUSTER`. **Every check of L6-2 and L6-3 starts with three empty disks**, so do not keep anything there that you still need.

## Core ideas

### 1. The engine copies, not the cluster

A cluster in ClickHouse is a list of servers in a config file. `ON CLUSTER` sends a **statement** to each server on that list, and nothing else: afterwards there are three tables that happen to have the same name.

Copying rows is the job of the **table engine**. Every MergeTree engine has a replicated twin: `ReplicatedMergeTree`, `ReplicatedReplacingMergeTree`, and so on. It takes two things:

- a **path** in Keeper, which says *which table* this is. Tables with the same path are copies of each other.
- a **replica name**, which says *which copy* this is.

Both can use macros, values that each server fills in for itself: `{shard}` and `{replica}`. Ask a server for its own with `SELECT * FROM system.macros`.

![Two tables made with ON CLUSTER. With MergeTree, server 2 has an empty table of its own; with ReplicatedMergeTree, it fetches the rows of server 1.](../figures/l6-on-cluster.svg)

1. Rows are inserted on server 1.
2. Server 2 has a table with the same name, and nothing connects the two.
3. The same INSERT, into a replicated table.
4. Server 2 has the same path in Keeper, so it is a copy and fetches the new part.

There is no leader for writes. You can INSERT on any copy, and the others fetch the new part from it.

### 2. Keeper is the memory they share

The rows travel from server to server. What travels through **Keeper** is the list: which parts exist, who has them, which merge comes next, which blocks were already inserted. That is why a batch that is repeated on *another* server is still recognized, as in L2 on one server.

Keeper has to agree with itself, so it works only while a **majority** of its members is up: two of three. Without a majority a server still answers queries from what it has, but the table is read-only, because nobody can write the list.

### 3. What does OK mean on a cluster?

In L2, OK meant "on disk". On a cluster the question is: on *whose* disk? Replication is **asynchronous**: the server answers as soon as it has the rows itself, and the others fetch them a moment later. Usually that moment is milliseconds. If the link between the servers is slow and the server dies in that moment, the batch is gone, although the loader heard OK.

`insert_quorum` makes the INSERT wait until so many copies have it. Think about both ends: with too few copies, one lost disk is enough. With too many, one server that is down stops every INSERT.

![A timeline of a disk that is lost after an OK. With one copy the batch is gone; with a quorum of two, server 2 has it.](../figures/l6-quorum.svg)

1. The loader sends batch 7 to server 1.
2. Server 1 has it on its disk and says OK. The others fetch it a moment later.
3. The disk is lost before that moment. Nobody else has the batch.
4. The same batch with `insert_quorum = 2`.
5. The OK comes when server 2 has it as well. After that, one disk may go.

### 4. A new machine with an old name

A server that was only down catches up by itself: it knows its tables, asks Keeper what it missed, and fetches it.

A **new** machine knows nothing. It has no tables, so there is nothing to catch up. And Keeper still remembers the dead server's copy under the name the new one wants to use. The [docs](https://clickhouse.com/docs/reference/engines/table-engines/mergetree-family/replication#recovery-after-complete-data-loss) describe two ways out. Whichever you take, write it down as a script *before* the night you need it.

## Quests

`quest show` is the brief for each quest: the traffic, the steps, where the code is, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L6-1 One table on three servers

Write your prediction in `NOTES.md` under **L6-1 Prediction** first. Then create a table, insert on server 1, and read on server 3:

```bash
quest up --cluster
quest sql --server 1 -q "
  CREATE TABLE default.notes ON CLUSTER studio (id UInt64)
  ENGINE = ReplicatedMergeTree('/clickhouse/tables/{shard}/notes', '{replica}') ORDER BY id"
quest sql --server 1 -q "INSERT INTO default.notes VALUES (1)"
quest sql --server 3 -q "SELECT * FROM default.notes"
```

Now server 3 misses an INSERT:

```bash
quest down --server 3
quest sql --server 1 -q "INSERT INTO default.notes VALUES (2)"
quest up --server 3
quest sql --server 3 -q "SELECT * FROM default.notes ORDER BY id"
quest sql --server 3 -q "SELECT replica_name, is_readonly, active_replicas, total_replicas FROM system.replicas WHERE table = 'notes'"
```

And now only one of three is left. The setting makes the INSERT give up within seconds instead of trying for a long time:

```bash
quest down --server 3
quest down --server 2
quest sql --server 1 -q "SELECT * FROM default.notes ORDER BY id"
quest sql --server 1 --insert_keeper_max_retries 0 -q "INSERT INTO default.notes VALUES (3)" || echo "refused"
```

Write **L6-1 Observation**, then run `quest check L6-1`. Clean up with `quest up --cluster` and `quest sql --server 1 -q "DROP TABLE default.notes ON CLUSTER studio"`.

### 🔵 L6-2 Three copies

quest runs `schema.sql` on server 1 only, so the file has to reach the others by itself. After a check the cluster keeps running. Ask each server:

```bash
for n in 1 2 3; do quest sql --server $n -q "SELECT hostName(), getMacro('replica'), count() FROM studio.game_events"; done
quest sql --server 1 -q "SELECT table, zookeeper_path, replica_name, total_replicas FROM system.replicas"
```

### 💀 L6-3 The server that never came back

You change two files: `insert.sql`, the statement the loader sends, and `replace.sh`, the runbook for the new machine. quest runs the runbook once Keeper has noticed that the old server is gone. In real life that takes as long as the session timeout, 30 seconds by default and 5 here.

To practise the runbook without the traffic, break a server yourself after a check:

```bash
quest down --server 1
rm -r .quest/cluster/server1
quest up --server 1
quest sql --server 1 -q "CREATE DATABASE studio"
bash levels/L6-one-server-is-not-enough/replace.sh
```

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

**What we chose:** `ReplicatedMergeTree` with one path for all three servers, `insert_quorum = 2`, and a runbook that makes Keeper forget the dead copy before the new one takes its name.

| `insert_quorum` | What OK means | One server down | When it is the right choice |
|---|---|---|---|
| 0 (the default) | One server has it | INSERTs go on | Logs and metrics, or a source that can send everything again, such as Kafka |
| 2, or `'auto'` for a majority (our choice) | A lost disk cannot take it away | INSERTs go on | Settlement, and anything nobody can send again |
| 3, all copies | Every reader sees it | **Every INSERT fails** | Hardly ever |

| Way back for a new machine | What you do | When it is the right choice |
|---|---|---|
| Forget and join (our choice) | `SYSTEM DROP REPLICA 'server1' FROM TABLE ...` on a healthy server, then the same `CREATE TABLE` on the new one | A few tables, or a script that goes through all of them |
| A flag for all tables | Copy the metadata files from a healthy server, set `force_restore_data`, restart | Many tables that were all replicated |
| A `Replicated` database | The new server joins the database and gets its tables by itself | New clusters: table definitions are replicated, too |

**What our setup still loses.** We measured a trap in ClickHouse 26.8.74 that `insert_quorum = 2` alone does not close. A server takes a batch, dies *before* a second copy exists, and the loader correctly hears no OK. It sends the same batch to another server. For some seconds the answer is "Unknown quorum status". After that it is **OK, although no table has the rows**: the batch counts as known, and the part that nobody could deliver was given up.

If the server comes back with its disk, it does not put the part back either. It moves it aside, as `noquorum_all_...` in `system.detached_parts`. An operator who knows this can save the rows: rename the part's directory in `detached/` to the name without `noquorum_`, and run `ALTER TABLE ... ATTACH PART '...'`. If the disk is gone, so are the rows.

This is a known bug, [#136103](https://github.com/ClickHouse/ClickHouse/issues/136103). [The fix](https://github.com/ClickHouse/ClickHouse/pull/141536) was merged on 16 December 2026: such a retry then fails instead of saying OK. We found no sign of it in a 26.8 release yet, so check the release notes before you rely on it.

So treat an INSERT without an answer as an open question, not as "try until OK": after the retry, look whether the batch is in the table, for example by a batch ID or its first and last `event_id`. With `insert_quorum_parallel = 0` we got no false OK. Instead, every INSERT was refused until the lost server was back.

**Is this a backup?** No. A `DROP TABLE` or a wrong `DELETE` is replicated as reliably as your rows. You need [backups](https://clickhouse.com/docs/concepts/features/backup-restore/overview) as well.

## Official docs

- [Data replication](https://clickhouse.com/docs/reference/engines/table-engines/mergetree-family/replication), with the recovery after a complete data loss
- [insert_quorum](https://clickhouse.com/docs/reference/settings/session-settings/insert-quorum)
- [ClickHouse Keeper](https://clickhouse.com/docs/guides/oss/deployment-and-scaling/keeper)
- [SYSTEM statements](https://clickhouse.com/docs/reference/statements/system), such as `SYSTEM DROP REPLICA`
- [system.replicas](https://clickhouse.com/docs/reference/system-tables/replicas)
