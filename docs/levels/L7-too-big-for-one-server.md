# L7 · Too Big for One Server

> 📖 Read first, in the ClickHouse docs: [Table shards and replicas](https://clickhouse.com/docs/guides/oss/deployment-and-scaling/shards)<br>
> 🎯 Quests: [L7-1](../quests/L7-1.md) 🟢 · [L7-2](../quests/L7-2.md) 🔵 · [L7-3](../quests/L7-3.md) 💀 · [L7-4](../quests/L7-4.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

The game got popular, and the events no longer fit on one server. The previous owner spread them over three, one month per server. It is November, so one server is on fire and two are bored. Marketing and support complain about their queries, and on Event Night there is a counter on the wall that everybody trusts.

## The lab in this level

The same three servers as in L6, under another cluster name: `ON CLUSTER shards`. There they are **three parts of one table, without copies**, so that you see what sharding does by itself. Real clusters have both: each shard is a group of replicas as in L6. `quest up --cluster` starts the servers, and every check of L7-2 and L7-3 starts them with empty disks.

## Core ideas

### 1. Shards hold parts, replicas hold copies

A replica protects you from losing a server. A **shard** makes room: with three shards, each server stores a third of the rows and does a third of the work.

It also makes everything harder. A query needs all shards to be right, joins may need rows from two servers, and three servers fail three times as often as one. So shard when one server with the right sorting key (L3) and the right types is really not enough, and not before.

![Three replicas hold all rows each; three shards hold a third each, so a missing server is a missing third.](../figures/l7-shards.svg)

1. Every replica has everything. One may be away.
2. Every shard has its own part. If one is away, nobody else has its rows.

### 2. A table that holds nothing

There are two tables:

- a **local** table on each server, here `game_events_local`. It is a normal MergeTree table and holds that server's rows.
- a **distributed** table, here `game_events`. It holds no rows. It sends a query to all shards and puts their answers together, and it splits an INSERT by the sharding key.

```
                              ┌──▶ server 1: game_events_local   (a third)
SELECT ... FROM game_events ──┼──▶ server 2: game_events_local   (a third)
                              └──▶ server 3: game_events_local   (a third)
```

For counts and sums each shard adds up its own rows, and the server you asked adds up three numbers. For `uniqExact` the shards send unfinished states, as in L5, so a player on two shards still counts once.

### 3. The sharding key

`Distributed(cluster, database, local table, key)`: the remainder of the key divided by the number of shards decides where a row goes. A good key does three things:

- It **spreads**: many different values, none of them huge. The fullest server decides how fast the cluster is.
- It **keeps together what is asked together**. If all rows of a player are on one server, that server can answer questions about the player alone.
- It is **the same for the same row**, every time. A batch that is sent again should be split the same way again.

A key that is text needs a hash function around it, such as `cityHash64(...)`.

### 4. Subqueries on shards

A distributed query is sent to every shard as text. Each shard runs all of it, the subquery included, and `game_events_local` in a subquery means *that server's* part.

So `player_id IN (SELECT player_id FROM game_events_local ...)` compares the logins on a server with the purchases on the same server. If a player's rows are spread, most pairs are never found. **There is no error.** The number is just too small.

![The login and the purchase of the player Fox on two servers, where neither finds the pair, and on one server, where it is found.](../figures/l7-subquery.svg)

1. Server 1 has the login and looks for a purchase among its own rows.
2. Server 2 has the purchase and looks for a login among its own. Neither finds the pair, and neither says so.
3. Both rows are on server 1, and it finds the pair.
4. Server 2 has nothing of Fox and misses nothing.

Two ways out:

- Choose a key that puts the rows of a pair on the same server. Then the local subquery is right, and nothing has to travel.
- Write `GLOBAL IN` with the distributed table inside. The server you ask runs the subquery once, on all shards, and sends the result to everybody. The same exists for joins: `GLOBAL JOIN`.

With the distributed table inside and without `GLOBAL`, ClickHouse refuses the query, because every server would ask every other one.

### 5. What does OK mean here?

By default, an INSERT into a distributed table is done in the **background**. The server that takes it stores its own part, puts the parts for the others into a queue on its disk, and says OK. The others get their rows a moment later, or when they are up again. Until then a query does not see them.

![A timeline of an INSERT into a distributed table. The OK comes while server 2's rows are still in a queue, and a query meanwhile misses them.](../figures/l7-queue.svg)

1. Server 1 takes the INSERT, stores its own rows, and puts the others into a queue.
2. It says OK.
3. A query asks all servers. Server 2 does not have its rows yet, so the number is too small.
4. The queue is sent. From now on every query sees them.

With [`distributed_foreground_insert`](https://clickhouse.com/docs/reference/settings/session-settings/distributed#distributed_foreground_insert), OK means that every shard has stored its rows. The price: if one shard is down, the INSERT fails.

Either way, a repeated batch has to be recognized **on every shard**. Think of L2: which table remembers earlier INSERTs, and what does it compare?

### 6. When a shard does not answer

Without a copy, a third of the rows is simply not there while a server is down. A query can do two things about that: fail, which is the default, or leave the shard out and answer with the rest, which is `skip_unavailable_shards`. The answer then looks like any other answer.

## Quests

`quest show` is the brief for each quest: the traffic, the steps, where the code is, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L7-1 One table in three parts

Write your prediction in `NOTES.md` under **L7-1 Prediction** first. Then create both tables and insert nine rows through server 1:

```bash
quest up --cluster
quest sql --server 1 -q "
  CREATE TABLE default.clicks_local ON CLUSTER shards (id UInt64, player String) ENGINE = MergeTree ORDER BY id"
quest sql --server 1 -q "
  CREATE TABLE default.clicks ON CLUSTER shards AS default.clicks_local
  ENGINE = Distributed(shards, default, clicks_local, id)"
quest sql --server 1 -q "
  INSERT INTO default.clicks SELECT number, concat('player', toString(number % 4))
  FROM numbers(9) SETTINGS distributed_foreground_insert = 1"
```

Ask server 2 for its part, and for the whole:

```bash
quest sql --server 2 -q "SELECT * FROM default.clicks_local ORDER BY id"
quest sql --server 2 -q "SELECT count() FROM default.clicks"
quest sql --server 2 -q "SELECT _shard_num, groupArray(id) FROM default.clicks GROUP BY _shard_num ORDER BY _shard_num"
```

How many different players are there? Each shard counts its own, and then the distributed table counts:

```bash
quest sql --server 2 -q "SELECT _shard_num, uniqExact(player) FROM default.clicks GROUP BY _shard_num ORDER BY _shard_num"
quest sql --server 2 -q "SELECT uniqExact(player) FROM default.clicks"
```

Write **L7-1 Observation**, then run `quest check L7-1`. Clean up with `quest sql --server 1 -q "DROP TABLE default.clicks ON CLUSTER shards"`, and the same for `clicks_local`.

### 🔵 L7-2 The right key

quest makes three million events on server 1, inserts them into `game_events`, and runs the two queries in `queries/`. After a check, the tables stay. See where rows are, and what a query would ask:

```bash
quest sql --server 1 -q "SELECT _shard_num, count() FROM studio.game_events GROUP BY _shard_num"
quest sql --server 1 -q "SELECT cityHash64('p0004242') % 3 + 1 AS shard"
```

### 💀 L7-3 A third of the truth

You change three files: the tables in `schema.sql`, the loader's `insert.sql`, and the counter's `live.sql`. quest asks the counter's question several times a second, and right after every OK. An error is fine. A number that lacks events which had their OK is not.

After a check, look at what each server still has to send to others, and at the parts that repeated INSERTs left:

```bash
quest sql --server 1 -q "SELECT table, data_files, error_count, last_exception FROM system.distribution_queue"
quest sql --server 1 -q "SELECT event_type, count() FROM system.part_log WHERE table = 'game_events_local' GROUP BY event_type"
```

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

**What we chose:** `cityHash64(player_id)` as the key, a deduplication window on the local tables, `distributed_foreground_insert = 1` for the loader, and no `skip_unavailable_shards` on the wall.

| Sharding key | Spread | One player | Purchases and logins of a player | When it is the right choice |
|---|---|---|---|---|
| Hash of the player (our choice) | Even | One server | On the same server | Most questions are about players, sessions, or customers |
| `rand()` | Even | All servers | Need `GLOBAL` | Logs that are only counted. Repeated batches are split in another way, so they are stored twice |
| Month or day | All new rows on one server | All servers, or one for a day | Only within the same day | Hardly ever. Use partitions for time |
| Hash of the event type | A few values, very uneven | All servers | Need `GLOBAL` | Never |

In our measurements, `rand()` with the local subquery found 1,314 of 3,397 returning players, without any error.

| INSERT | OK means | A shard is down | When it is the right choice |
|---|---|---|---|
| Background (the default) | One server has a note to send the rows | INSERTs go on, and readers miss the rows until they arrive | Many small writers, and numbers that may lag |
| Foreground (our choice) | All shards have them | INSERTs fail until it is back | Readers count on what was confirmed. Give each shard a replica, and one lost server stops nothing |
| Straight into the local tables | This shard has them | The loader decides | Very large volumes, with a loader that knows the key |

**When is `skip_unavailable_shards` fine?** When the reader sees that something is missing, or does not care: a search over logs, for example. Then say so next to the number.

**What does a fourth server do?** Nothing at first. ClickHouse does not move rows that are already there, and with a new number of shards the key sends a player's new rows somewhere else than the old ones. So plan the number of shards for a few years, or plan the move. That is L8.

## Official docs

- [Distributed table engine](https://clickhouse.com/docs/reference/engines/table-engines/special/distributed)
- [IN operators and distributed subqueries](https://clickhouse.com/docs/reference/statements/in)
- [skip_unavailable_shards](https://clickhouse.com/docs/reference/settings/session-settings/skip-unavailable-shards)
- [An example with two shards and two replicas](https://clickhouse.com/docs/guides/oss/deployment-and-scaling/examples/2-shards-2-replicas)
- [Scaling a cluster](https://clickhouse.com/docs/guides/oss/deployment-and-scaling/scaling-clusters)
