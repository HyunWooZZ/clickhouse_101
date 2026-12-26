# L11 · The Query That Ate the Server

> 📖 Read first, in the ClickHouse docs: [Memory overcommit](https://clickhouse.com/docs/concepts/features/configuration/settings/memory-overcommit)<br>
> 🎯 Quests: [L11-1](../quests/L11-1.md) 🟢 · [L11-2](../quests/L11-2.md) 🔵 · [L11-3](../quests/L11-3.md) 💀 · [L11-4](../quests/L11-4.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

The analysts have discovered ClickHouse. Their reports are short, their results are short, and at noon the server refuses INSERTs. Nobody did anything wrong: each query stayed far below its limit. All of them live in the same 2 GB, and memory is the one thing a server cannot be slow with. It has some, or it says no. Tonight you make two reports smaller, and then you decide who may take how much.

> ⚠️ Every check of L11-2 and L11-3 deletes all users, roles, settings profiles, quotas, and workloads that were made with SQL on the lab's server.

## Core ideas

### 1. A query remembers what it cannot give away yet

ClickHouse reads a table in blocks. A filter looks at a block, passes on what matches, and forgets it: it needs almost no memory, however large the table is. Other steps cannot answer before they have seen the last row, so they have to remember something:

| Step | What it keeps in memory | So it grows with |
|---|---|---|
| `GROUP BY` | One **state** for each group and aggregate function | The number of groups, and the size of a state |
| `JOIN` | A hash table of all rows of the right side | The rows and columns of that side |
| `ORDER BY` | All rows, unless a small `LIMIT` says how many matter | The rows and columns that are sorted |
| `DISTINCT`, `IN (SELECT ...)` | Every different value | The number of different values |

States are very different in size. `count()` and `sum()` keep one number. `uniqExact(x)` keeps every different value of `x`. `groupArray(x)` keeps every value. Thirty groups can be more than thirty million.

How much a query took at its peak is in `system.query_log`, in the column `memory_usage`. There is no better first question than this one.

### 2. What does not fit may go to disk

`GROUP BY`, `ORDER BY`, and `JOIN` can write a part of what they keep to disk, and put the pieces together at the end. This is called **spilling**, or an external `GROUP BY`. It can cost time, and never correctness. There are two ways to say when it begins:

| Setting | It begins when the query has used |
|---|---|
| `max_bytes_before_external_group_by` (and `..._sort`, `..._join`) | This many bytes. 0, the default, means that the other setting decides |
| `max_bytes_ratio_before_external_group_by` (and the same two) | This share of the memory that it may take: 0.5 by default |

What goes to disk is whole groups. The state of **one** group is never cut in two, so a few very large states do not become smaller by this.

### 3. A full server stops its largest query

A refusal names the limit that was reached, and that is the first thing to read:

| The message says | The limit | What counts |
|---|---|---|
| `Query memory limit exceeded` | `max_memory_usage` | This query |
| `User memory limit exceeded` | `max_memory_usage_for_user` | All queries of this user that run now |
| `(total) memory limit exceeded` | `max_server_memory_usage` | Everything on the server: queries, INSERTs, merges, caches |

The first limit stops the query that reached it. The other two are different: when many queries fill a server together, somebody has to go so that the others can go on. ClickHouse compares what each query has taken, and stops the **largest** one. The message then says `Query was selected to stop by OvercommitTracker`. If that does not free enough in time, the query that asked for more is refused as well, however small it is. An INSERT is a query like any other, and nobody asks whether it was more important.

![A timeline of a report, a dashboard, and an INSERT on one server. When the memory is full, the report is stopped because it is the largest.](../figures/l11-overcommit.svg)

1. A report takes more and more memory.
2. An INSERT asks for a little, and the server is full.
3. The report has taken the most, so it is the one that is stopped. The others go on.

### 4. A limit is for a query, a user, or everybody

Limits are settings. A **settings profile** is a named set of them, and `TO` says for whom:

```sql
CREATE SETTINGS PROFILE some_name SETTINGS max_threads = 2, max_execution_time = 60 TO some_user, some_role
```

A setting in a profile is where a session **starts**. It is not a rule yet: whoever runs a query can put another value behind `SETTINGS`. A constraint makes it a rule: `max_threads = 2 MAX 4`, or `max_threads = 2 READONLY`.

There is more than one way to keep a crowd small:

| What | It limits | Who comes too late |
|---|---|---|
| `max_memory_usage`, `max_memory_usage_for_user` | Memory, of one query or of all of a user's together | Begins, and then somebody is stopped halfway |
| `max_concurrent_queries_for_user` | How many queries a user runs at once | Is refused before it begins |
| A [workload](https://clickhouse.com/docs/concepts/features/configuration/server-config/workload-scheduling) with `max_concurrent_queries` | How many queries of a group run at once | Waits |
| A [quota](https://clickhouse.com/docs/concepts/features/configuration/server-config/quotas) | How many queries, rows, or seconds in an hour or a day | Is refused until the hour is over |

To choose a number, begin with the whole server, and take away what others need: the server itself, the loader, the dashboards, and some air. Memory that a query gives back is not free in the same moment.

## Quests

`quest show` is the brief for each quest: the traffic, the steps, where the code is, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L11-1 Where the memory goes

Write your prediction in `NOTES.md` under **L11-1 Prediction** first. Then count ten million groups, once as ClickHouse likes it, and once with the disk from early on. `log_comment` is a label that you find again in the query log:

```bash
quest sql --log_comment "as usual" -q "
  SELECT count() FROM (SELECT concat('player', toString(number)) AS player, count() FROM numbers(10000000) GROUP BY player)"
quest sql --log_comment "disk early" --max_bytes_before_external_group_by 100000000 -q "
  SELECT count() FROM (SELECT concat('player', toString(number)) AS player, count() FROM numbers(10000000) GROUP BY player)"
quest sql -q "SYSTEM FLUSH LOGS query_log"
quest sql -q "
  SELECT log_comment, formatReadableSize(memory_usage) AS peak_memory, query_duration_ms AS ms,
         formatReadableSize(ProfileEvents['ExternalProcessingCompressedBytesTotal']) AS written_to_disk
  FROM system.query_log
  WHERE type = 'QueryFinish' AND log_comment IN ('as usual', 'disk early')
  ORDER BY event_time_microseconds DESC LIMIT 2 FORMAT PrettyCompact"
```

Now make a guest who may take 50 MB, and let them try the same. The message says which limit was reached:

```bash
quest sql -q "CREATE USER guest SETTINGS max_memory_usage = 50000000 READONLY"
quest sql --user guest -q "
  SELECT count() FROM (SELECT concat('player', toString(number)) AS player, count() FROM numbers(10000000) GROUP BY player)" || true
quest sql --user guest -q "SELECT 1 SETTINGS max_memory_usage = 0" || true
quest sql -q "SHOW CREATE USER guest"
quest sql -q "DROP USER guest"
```

Write **L11-1 Observation**, then run `quest check L11-1`.

### 🔵 L11-2 Two reports on a diet

The check runs both files as the user `analyst` and prints the peak memory of each. The tables, the user, and the limit stay until the next check, so you can go on by hand:

```bash
quest sql --user analyst --queries-file levels/L11-the-query-that-ate-the-server/daily-players.sql
quest sql -q "SHOW CREATE SETTINGS PROFILE analysts"
quest sql -q "
  SELECT formatReadableSize(memory_usage), type, left(query, 60) FROM system.query_log
  WHERE user = 'analyst' AND type != 'QueryStart' ORDER BY event_time_microseconds DESC LIMIT 5"
```

### 💀 L11-3 Everybody wants a report

When a check did not pass, the query log still knows what happened, to whom, and why:

```bash
quest sql -q "
  SELECT user, count(), formatReadableSize(max(memory_usage)) AS largest, any(left(exception, 200)) AS example
  FROM system.query_log
  WHERE type != 'QueryStart' AND user != 'default' AND event_time > now() - INTERVAL 5 MINUTE
  GROUP BY user, exception_code ORDER BY user FORMAT Vertical"
quest sql -q "SELECT * FROM system.settings_profile_elements WHERE profile_name != 'default' FORMAT Vertical"
quest sql --user analyst -q "SELECT name, value, readonly FROM system.settings WHERE name LIKE 'max_memory_usage%'"
```

quest itself works as the user `default`. If your file has a rule `TO ALL`, quest takes `default` out of it, and nobody else.

For this quest, the server gives memory that a query returned back to the system at once (`memory_worker_purge_total_memory_threshold_ratio`). By default that can take seconds, and until then it counts against the server's limit. On a server of your own, leave more air than here.

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

**What we chose in L11-2:** make the states small, and let there be many of them.

Report 1, different players per day, 10 million events (26.8.74):

| Query | Without a limit | With 250 MB |
|---|---|---|
| `uniqExact(player_id)` per day (the starter) | 758 MB | Refused. 30 states, and none can be cut |
| `SELECT DISTINCT day, player_id`, then count | 976 MB | Refused. `DISTINCT` did not go to disk |
| `GROUP BY day, player_id`, then count (our choice) | 990 MB, more than the starter! | 142 MB, and 84 MB on disk |
| `uniqExact` in 16 slices of players, then add up | 915 MB | 141 MB, and 149 MB on disk |
| The starter with `optimize_aggregation_in_order = 1` | 79 MB | 84 MB. The table is sorted by time, so a day is finished before the next one begins |
| `uniq(player_id)` | — | 22 MB, and all 30 days are wrong: 309,141 instead of 307,461 on the first |

The last line but one is the best answer for this table, and it works because of `ORDER BY event_time`. Our choice works for any table. `uniq` is a good answer to another question, one where 1% does not matter.

Report 2, the three largest purchases per country:

| Query | Without a limit | With 250 MB |
|---|---|---|
| Collect everything (the starter) | Refused by the server itself, at 1.7 GB | Refused after 7 s and 588 MB on disk |
| The same with a filter | 888 MB | Refused |
| A filter, and `row_number()` | 419 MB | 184 MB |
| A filter, and `LIMIT 3 BY country` | 359 MB | 138 MB |
| A filter, and `groupArraySorted(3)` (our choice) | 294 MB | 130 MB. Its state never holds more than three |
| A filter, and `topK(3)` | — | 130 MB, and all 18 rows are wrong: it finds the most **frequent** values |

**And the JOIN?** Many texts say: put the small table on the right, or your memory is gone. On 26.8 that is no longer yours to do. The same join of 10 million events with 2 million players:

| | Peak memory |
|---|---|
| Players on the right | 239 MB |
| Events on the right | 238 MB: ClickHouse swapped the sides |
| Events on the right, with `query_plan_join_swap_table = 'false'` | 771 MB, and 68 MB on disk |

**What we chose in L11-3:** a queue for two, a limit for each query, and `READONLY` on both. At worst that is 2 × 500 MB for the analysts, and the other half of the server stays free.

What each file did in our runs, with 16 analysts on machines with 4 cores. Each was played at least 4 times, and the numbers are the smallest and the largest. They depend on the machine. The zeros do not. Reports that are stopped halfway are the price that nobody sees:

| `limits.sql` | INSERTs refused | Dashboard refused | Reports stopped halfway |
|---|---|---|---|
| 1 GB a query (the starter) | 5 to 31 | 3 to 34 | 36 to 143 |
| 300 MB a query, `READONLY` | 7 to 21 | 2 to 27 | 19 to 85 |
| 300 MB a query, 500 MB for all analysts, without `READONLY` | 6 to 28 | 1 to 17 | 14 to 113 |
| The same with `READONLY`, but `TO ALL` | All of them: the loader needs 460 MB | 0 | 163 to 475 |
| A quota of 100 queries an hour | 3 to 8 | 3 to 16 | 82 to 92, and after 100 queries nobody gets a report |
| The loader is never chosen (`memory_overcommit_ratio_denominator_for_user = 0`) | 2 to 11 | 2 to 33 | 75 to 364: the server is as full as before |
| 500 MB for all analysts, `READONLY` | 0 | 0 | 145 to 339: they stop one another. On the slowest machines, only 1 of 25 reports was ever finished |
| `max_concurrent_queries_for_user = 2` | 0 | 0 | 0. Whoever comes third is refused at once, and asked again 105 to 258 times |
| A workload with two at a time (our choice) | 0 | 0 | 0, and nobody has to ask twice |

Three things that surprised us while we measured:

- **A small INSERT hardly notices a full server.** With 124 MB, the loader was smaller than every report, and ClickHouse stopped reports instead. With 460 MB, it became the largest query, and the first to go.
- **One query can raise the limit for all queries of its user.** While a query runs that sets `max_memory_usage_for_user` higher, the higher number counts for everybody with that login. And a `MAX` alone does not stop everything: `0` is below every maximum, and it means "no limit".
- **A limit also decides when the disk is used.** Spilling begins at about half of what a query may take. The report took 238 MB and 0.6 s without a limit. With a limit of 300 MB it took 204 MB, 1.3 s, and 52 MB on disk, although 238 MB would have fitted.

**A login for each person** would help as well. Then `max_memory_usage_for_user` is about one person, nobody can raise it for the others, and the log says who it was.

## Official docs

- [Memory overcommit](https://clickhouse.com/docs/concepts/features/configuration/settings/memory-overcommit)
- [Restrictions on query complexity](https://clickhouse.com/docs/concepts/features/configuration/settings/query-complexity)
- [Settings profiles](https://clickhouse.com/docs/concepts/features/configuration/settings/settings-profiles), [CREATE SETTINGS PROFILE](https://clickhouse.com/docs/reference/statements/create/settings-profile), [constraints on settings](https://clickhouse.com/docs/concepts/features/configuration/settings/constraints-on-settings)
- [Quotas](https://clickhouse.com/docs/concepts/features/configuration/server-config/quotas), [CREATE QUOTA](https://clickhouse.com/docs/reference/statements/create/quota)
- [Workload scheduling](https://clickhouse.com/docs/concepts/features/configuration/server-config/workload-scheduling)
- [GROUP BY in external memory](https://clickhouse.com/docs/reference/statements/select/group-by), [JOIN](https://clickhouse.com/docs/reference/statements/select/join), [LIMIT BY](https://clickhouse.com/docs/reference/statements/select/limit-by)
- [system.query_log](https://clickhouse.com/docs/reference/system-tables/query_log)
