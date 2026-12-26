# L9 · The Pager

> 📖 Read first, in the ClickHouse docs: [Monitoring](https://clickhouse.com/docs/guides/oss/deployment-and-scaling/monitoring/monitoring)<br>
> 🎯 Quests: [L9-1](../quests/L9-1.md) 🟢 · [L9-2](../quests/L9-2.md) 🔵 · [L9-3](../quests/L9-3.md) 💀 · [L9-4](../quests/L9-4.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

Last month a server stopped getting new rows on a Friday. Nobody noticed until Monday, when finance asked why two dashboards disagreed. There were alerting rules. They had been quiet the whole weekend, and that had looked like good news. From now on you carry the pager, so you decide what it says.

## The lab in this level

The cluster of L6, watched by a real [Prometheus](https://prometheus.io/docs/introduction/overview/).

| Command or address | What it is |
|---|---|
| `quest up --prometheus` | Starts the cluster, and Prometheus with your `alerts.yml`. Run it again after you changed the file |
| `http://127.0.0.1:28307/query` | Ask Prometheus, and see numbers over time |
| `http://127.0.0.1:28307/alerts` | Your alerts: quiet, pending, or firing |
| `http://127.0.0.1:28304/metrics` | What server 1 says about itself. 28305 and 28306 are servers 2 and 3 |

Prometheus looks **once a second** here. In real life it is every 15 or 30 seconds, so read a second in the lab as a good part of a minute.

## Core ideas

### 1. Three kinds of numbers

ClickHouse describes itself in system tables, and offers the same numbers to Prometheus:

| System table | Name in Prometheus | What it is |
|---|---|---|
| `system.metrics` | `ClickHouseMetrics_...` | How many right now: merges, connections, read-only tables. Goes up and down |
| `system.asynchronous_metrics` | `ClickHouseAsyncMetrics_...` | Measured once a second: memory, disk, the most parts in a partition, the longest replication delay |
| `system.events` | `ClickHouseProfileEvents_...` | How often since the server started: queries, inserted rows, failures. **Only goes up**, and starts at 0 after a restart |

System tables tell you more, but only while the server answers. Prometheus asks from outside and keeps the past. It also adds a number of its own, `up`: 1 if the server answered, 0 if not.

### 2. From a number to a page

An alerting rule is a query. For each result it returns, there is an alert:

```yaml
- alert: DiskAlmostFull
  expr: ClickHouseAsyncMetrics_FilesystemMainPathAvailableBytes < 10e9
  for: 5s
  labels: {severity: page}
```

- `expr` picks the servers in trouble. Each keeps its labels, so an alert knows its `server`. An aggregation such as `max(...)` throws them away.
- `for` waits: the alert is **pending** until the query has returned the server all this time, and only then **firing**.
- `severity: page` is our agreement. It wakes somebody up. Everything else can wait until morning.

### 3. Watch what hurts

Start from what must not happen, not from the metrics there are: *readers see old data*, *nobody can write*, *a server is gone*. Then look for the number that moves in that case, and **cause the case to see that it does**. A rule that has never fired is a guess.

Names mislead. An INSERT that cannot finish has not failed: it waits, tries again, and waits. A connection that is open may be useless. Whoever only counts errors hears nothing.

And a dead server says nothing at all. A rule on one of its metrics has no result then, which looks exactly like "all is well".

![A timeline of a crash and two rules. A rule on one of the server's metrics has no result before and after; a rule on up fires.](../figures/l9-silence.svg)

1. Server 2 crashes. It sends no more numbers.
2. A rule on one of its metrics has nothing to compare. No result looks the same as before.
3. Prometheus itself notes that the server did not answer: `up` is 0.

### 4. A page has to be worth it

Whoever is woken up should be able to do something, now. If the trouble goes away by itself, or can wait until morning, it is not a page. Pages for nothing are not harmless: after a few of them, people sleep through the real one.

### 5. Counters, gauges, and time

A number that goes up and down can be compared with a limit. A **counter** cannot: `> 0` is true forever after the first time. Ask how fast it grows, with `rate(...[10s])` or `increase(...[10s])`.

Most noise is short, and most incidents are not. Waiting tells them apart, with `for`, or with a window in the query such as `min_over_time(...[5s])`. But every second you wait is added to every real incident. How long is the longest harmless case, and how long may the page take?

![A timeline of a short peak and a real incident. Without a waiting time both wake somebody; with one, only the incident does, a few seconds later.](../figures/l9-for.svg)

1. A merge moves the number for a moment.
2. An incident begins, and the number stays too high.
3. Without `for`, the short peak has woken somebody already.
4. With `for: 5s`, the peak was over while the alert was pending. The incident fires, five seconds later.

## Quests

`quest show` is the brief for each quest: the traffic, the steps, where the code is, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L9-1 What a server says about itself

Write your prediction in `NOTES.md` under **L9-1 Prediction** first. Then create a table on three servers, and stop server 2 from fetching new rows:

```bash
quest up --prometheus
quest sql --server 1 -q "
  CREATE TABLE default.pulse ON CLUSTER studio (id UInt64)
  ENGINE = ReplicatedMergeTree('/clickhouse/tables/{shard}/pulse', '{replica}') ORDER BY id"
quest sql --server 2 -q "SYSTEM STOP FETCHES default.pulse"
quest sql --server 1 -q "INSERT INTO default.pulse VALUES (1)"
```

Ask server 2 how it is, twice:

```bash
quest sql --server 2 -q "SELECT table, queue_size, absolute_delay FROM system.replicas"
sleep 5
quest sql --server 2 -q "SELECT table, queue_size, absolute_delay FROM system.replicas"
```

The same number, as Prometheus sees it, for all three servers:

```bash
curl -s http://127.0.0.1:28305/metrics | grep ReplicasMaxAbsoluteDelay
curl -s 'http://127.0.0.1:28307/api/v1/query?query=ClickHouseAsyncMetrics_ReplicasMaxAbsoluteDelay'
```

Open `http://127.0.0.1:28307/query` in a browser, enter `ClickHouseAsyncMetrics_ReplicasMaxAbsoluteDelay`, and choose *Graph*. Then let server 2 catch up, and watch the line:

```bash
quest sql --server 2 -q "SYSTEM START FETCHES default.pulse"
sleep 3
quest sql --server 2 -q "SELECT table, queue_size, absolute_delay FROM system.replicas"
```

Write **L9-1 Observation**, then run `quest check L9-1`. Clean up with `quest sql --server 1 -q "DROP TABLE default.pulse ON CLUSTER studio"`.

### 🔵 L9-2 Somebody has to know

After a check, the servers and Prometheus keep running, so **the night is still there**: open the graph and look at any metric during each incident. `quest check` prints when each began.

You can also cause them yourself, on the table `studio.game_events`:

```bash
quest down --server 3                                                        # a server is gone
quest sql --server 2 -q "SYSTEM STOP FETCHES studio.game_events"             # no rows from the others
quest down --server 2; quest down --server 3                                 # nobody can write
quest up --cluster                                                           # repair
```

Not sure what a metric is called? Compare a server before and after:

```bash
curl -s http://127.0.0.1:28304/metrics | grep -v '^#' | sort > before.txt
# cause something, wait a moment, and then:
curl -s http://127.0.0.1:28304/metrics | grep -v '^#' | sort | diff before.txt - | grep -v ProfileEvents
```

### 💀 L9-3 Let me sleep

The planned restart takes about 4 seconds, and at most 6. If this machine needs longer, quest accepts a page that waited for those 6 seconds.

Parts are the new topic. L2 showed that every INSERT makes one. ClickHouse 26.8 slows INSERTs down when a partition has 1,000 parts, and refuses them at 3,000. A healthy table here has fewer than ten, and a small script can bring it to about a hundred for a moment.

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

**What we chose:** four pages, each for something that hurts.

| Page | Rule | Why this number |
|---|---|---|
| ServerDown | `up == 0`, `for: 8s` | A planned restart takes about 4 seconds here, and at most 6 |
| ReplicaBehind | `ClickHouseAsyncMetrics_ReplicasMaxAbsoluteDelay > 10` | It grows by one every second, so the limit is also the waiting time |
| CannotWrite | `ClickHouseMetrics_ReadonlyReplica > 0`, `for: 5s` | A server is read-only for a moment after every start |
| TooManyParts | `ClickHouseAsyncMetrics_MaxPartCountForPartition > 300` | Well above the script, well below the 1,000 where INSERTs get slow |

**What we measured while nobody could write** (26.8.74, two of three servers gone):

| Metric on the last server | What it did |
|---|---|
| `ClickHouseMetrics_ReadonlyReplica` | 1 after 5 seconds, until the repair |
| `ClickHouseProfileEvents_FailedInsertQuery` | 0 all the time. The INSERTs were waiting |
| `ClickHouseMetrics_ZooKeeperSession` | 1, then 0 for 4 seconds, then 1 again. A rule on it fires by luck |

**What else belongs on a real pager?** The disk (L10), memory (L11), the age of the newest backup (L13), and a check from outside that inserts a row and reads it back. That last one notices trouble nobody thought of. Errors, CPU, slow merges, and long queues are better as tickets or on a dashboard: they help to find the cause once you know that something hurts.

**Who watches the watcher?** If Prometheus dies, there are no pages, which looks like a quiet night. Teams let it send a heartbeat to another system that pages when the heartbeat stops.

## Official docs

- [Monitoring ClickHouse](https://clickhouse.com/docs/guides/oss/deployment-and-scaling/monitoring/monitoring)
- [Prometheus endpoint](https://clickhouse.com/docs/concepts/features/connect-to-clickhouse/prometheus)
- [system.metrics](https://clickhouse.com/docs/reference/system-tables/metrics), [system.asynchronous_metrics](https://clickhouse.com/docs/reference/system-tables/asynchronous_metrics), [system.events](https://clickhouse.com/docs/reference/system-tables/events)
- [system.replicas](https://clickhouse.com/docs/reference/system-tables/replicas)
- Prometheus: [Alerting rules](https://prometheus.io/docs/prometheus/latest/configuration/alerting_rules/) and [query functions](https://prometheus.io/docs/prometheus/latest/querying/functions/)
