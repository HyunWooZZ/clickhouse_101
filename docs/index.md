# ClickHouse Quest

Learn ClickHouse by keeping a game studio's analytics alive.

You join **Partition Studio** as the on-call data engineer. Game servers emit events: logins, matches, purchases. Your code stores them in ClickHouse while the game injects real failures: the server crashes, answers get lost. A referee compares what the game produced with what your table holds, and grades you against explicit [SLAs and SLOs](slo.md).

- **You write the code, without AI.** Starter code in SQL and Java has `TODO`s that ask questions, and hints point to concepts and official docs, never to answers.
- **Real failures, real server.** A ClickHouse 26.8 LTS process on your machine, killed with SIGKILL at the worst moment.
- **Same game as [Kafka Quest](https://hyunwoozz.github.io/kafka_101/)**, same studio, next system.

## Start

Get the [repository](https://github.com/HyunWooZZ/clickhouse_101). You need Go, JDK 25, and about 2 GB of free memory, on Linux or macOS. The dev container brings everything.

```bash
make tools build              # ClickHouse and Prometheus into bin/, then quest and the Java programs
export PATH="$PWD/bin:$PATH"  # the dev container does this for you
quest doctor                  # is the lab healthy?
quest status                  # levels and progress
quest show                    # what to do now
```

`quest show` says what counts as passing and what to do, step by step, and links to the quest's web page: the same steps with pictures, commands, and background. Then run `quest check <quest>`. All commands are in the [README](https://github.com/HyunWooZZ/clickhouse_101#commands).

## Levels

| Level | You learn |
|---|---|
| [L1 First Table](levels/L1-first-table.md) | Parts, granules, what a query will read |
| [L2 Insert Night](levels/L2-insert-night.md) | Batching, what OK means, safe retries |
| [L3 The Slow Dashboard](levels/L3-the-slow-dashboard.md) | Sorting keys, types, projections |
| [L4 The Numbers Changed](levels/L4-the-numbers-changed.md) | Updates as rows, `FINAL`, really erasing data |
| [L5 Totals While You Sleep](levels/L5-totals-while-you-sleep.md) | Materialized views that survive a bad night |
| [L6 One Server Is Not Enough](levels/L6-one-server-is-not-enough.md) | Replication, Keeper, replacing a lost server |
| [L7 Too Big for One Server](levels/L7-too-big-for-one-server.md) | Sharding keys, distributed queries, honest numbers |
| [L8 Changing the Wings in Flight](levels/L8-changing-the-wings-in-flight.md) | DDL with a server away, rolling restarts, a third shard, all under traffic |
| [L9 The Pager](levels/L9-the-pager.md) | Metrics, Prometheus, alerts that are worth waking up for |
| [L10 The Disk Fills Up](levels/L10-the-disk-fills-up.md) | Codecs, TTLs, making room on a full disk |
| [L11 The Query That Ate the Server](levels/L11-the-query-that-ate-the-server.md) | Where memory goes, spilling, and limits that keep the others working |
| [L12 Stuck](levels/L12-stuck.md) | Mutations that never finish, a replica that Keeper forgot, rows waiting in `detached/` |
| [L13 The Day After](levels/L13-the-day-after.md) | Backups, their chain, and the way back when somebody drops the database |
| [L14 Who May See What](levels/L14-who-may-see-what.md) | Least privilege, row policies, views with a definer, rotating a password, auditing |
| [L15 The MySQL Next Door](levels/L15-the-mysql-next-door.md) | Copy a service's table and keep it right: late commits, deletes, types |
| [L16 Straight from Kafka](levels/L16-straight-from-kafka.md) | Kafka tables, offsets, broken messages, a replay nobody notices |
| [L17 Event Night](levels/L17-event-night.md) | The raid: estimate a design before you build it, then keep it alive while a server, a table, and the accounts go missing in one night |

한국어: [레벨 맵](ko/curriculum.md) · [설계](ko/design.md)
