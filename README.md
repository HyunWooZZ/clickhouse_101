# ClickHouse Quest

Learn ClickHouse by keeping a game studio's analytics alive.

You join **Partition Studio** as the on-call data engineer. Game servers emit events: logins, matches, purchases. Your code stores them in ClickHouse while the game injects real failures: the server crashes, answers get lost. A referee compares what the game produced with what your table holds, and grades you against explicit [SLAs and SLOs](docs/slo.md).

- **You write the code, without AI.** Starter code in SQL and Java with `TODO`s, and hints that point to concepts and official docs, never to answers.
- **Real failures, real server.** A ClickHouse 26.8 LTS process on your machine, killed with SIGKILL at the worst moment.
- **Same game as [Kafka Quest](https://github.com/HyunWooZZ/kafka_101)**, same studio, next system.

All 17 levels are playable. **Guides:** <https://hyunwoozz.github.io/clickhouse_101/> (also in [`docs/`](docs/)). In Korean: [level map](docs/ko/curriculum.md) and [design](docs/ko/design.md).

| Level | You learn |
|---|---|
| [L1 First Table](docs/levels/L1-first-table.md) | Parts, granules, what a query will read |
| [L2 Insert Night](docs/levels/L2-insert-night.md) | Batching, what OK means, safe retries |
| [L3 The Slow Dashboard](docs/levels/L3-the-slow-dashboard.md) | Sorting keys, types, projections |
| [L4 The Numbers Changed](docs/levels/L4-the-numbers-changed.md) | Updates as rows, `FINAL`, really erasing data |
| [L5 Totals While You Sleep](docs/levels/L5-totals-while-you-sleep.md) | Materialized views that survive a bad night |
| [L6 One Server Is Not Enough](docs/levels/L6-one-server-is-not-enough.md) | Replication, Keeper, replacing a lost server |
| [L7 Too Big for One Server](docs/levels/L7-too-big-for-one-server.md) | Sharding keys, distributed queries, honest numbers |
| [L8 Changing the Wings in Flight](docs/levels/L8-changing-the-wings-in-flight.md) | DDL with a server away, rolling restarts, a third shard, all under traffic |
| [L9 The Pager](docs/levels/L9-the-pager.md) | Metrics, Prometheus, alerts that are worth waking up for |
| [L10 The Disk Fills Up](docs/levels/L10-the-disk-fills-up.md) | Codecs, TTLs, making room on a full disk |
| [L11 The Query That Ate the Server](docs/levels/L11-the-query-that-ate-the-server.md) | Where memory goes, spilling, and limits that keep the others working |
| [L12 Stuck](docs/levels/L12-stuck.md) | Mutations that never finish, a replica that Keeper forgot, rows waiting in `detached/` |
| [L13 The Day After](docs/levels/L13-the-day-after.md) | Backups, their chain, and the way back when somebody drops the database |
| [L14 Who May See What](docs/levels/L14-who-may-see-what.md) | Least privilege, row policies, views with a definer, rotating a password, auditing |
| [L15 The MySQL Next Door](docs/levels/L15-the-mysql-next-door.md) | Copy a service's table and keep it right: late commits, deletes, types |
| [L16 Straight from Kafka](docs/levels/L16-straight-from-kafka.md) | Kafka tables, offsets, broken messages, a replay nobody notices |
| [L17 Event Night](docs/levels/L17-event-night.md) | The raid: estimate a design before you build it, then keep it alive while a server, a table, and the accounts go missing in one night |

## Start

You need Go, JDK 25, and about 2 GB of free memory, on Linux or macOS. The dev container brings everything.

```bash
make tools build              # ClickHouse and Prometheus into bin/, then quest and the Java programs
export PATH="$PWD/bin:$PATH"  # the dev container does this for you
quest doctor                  # is the lab healthy?
quest status                  # levels and progress
quest show                    # what to do now
```

`quest show` says what counts as passing and what to do, step by step, and links to the quest's web page: the same steps with pictures, commands, and background. Then run `quest check <quest>`.

## Commands

| Command | What it does |
|---|---|
| `quest status` | Levels, quests, score |
| `quest show [id]` | A quest on one screen, and a link to its web page; without an ID, the quest you are on. `--full` adds the reading, the prediction's question, the SLA, and why each SLO has its target |
| `quest check <id>` | Build, run, inject failures, and grade |
| `quest hint <id>` | Reveal the next hint (costs points when you pass; later hints cost more) |
| `quest up` / `quest down` | Start or stop the ClickHouse server. Your tables are kept |
| `quest sql` | Open a SQL client. `quest sql -q "SELECT 1"` runs one query |
| `quest up --prometheus` | Start the cluster and Prometheus with the alerts of L9 |
| `quest up --cluster` | Start the three servers of Act 2. `up`, `down`, and `sql` take `--server 2` for one of them |
| `quest up --mysql`, `quest mysql` | Start ClickHouse and MySQL, and ask MySQL (L15; install it with `make tools-mysql`) |
| `quest up --kafka` | Start ClickHouse and Kafka (L16; install it with `make tools-kafka`) |
| `quest reset <level>` | Restore a level's starter code (`--notes` resets notes too) |
| `quest doctor` | Diagnose the lab |
| `quest pledge` | Declare a no-AI run (shown as a badge) |
| `quest save` | Commit your record (`record/`) to push to your own repository |

Quests run in the database `studio`, which is emptied before every check. Keep your own tables in `default`. The cluster of Act 2 starts every check with empty disks.

## For people who build the course

`make test` runs the unit tests. `make verify LEVEL=L2-insert-night JOBS=2` proves that a level is fair: the starter and every wrong variant must fail, and the reference solution must pass. It plays in copies with servers of their own, so your files and your record are not touched. Reference solutions live on the `solutions` branch; look only after you pass. To verify a level, fetch them first: `scripts/fetch-solutions.sh` (`main` ignores the folder). A pull request that changes them pushes them to `solutions-pr/<its branch>`; a workflow moves them to `solutions` when it is merged. CI plays only the levels a pull request can affect (`scripts/ci-levels.sh`), and a push to `main` plays none that its pull request has just played (`scripts/ci-plan.sh`); every Sunday it plays them all. To build one level, work on a branch `level/L11`: only that level is checked there, with the solutions the branch carries itself. `scripts/check-guides.sh` runs the tutorials' commands exactly as the guides print them. How levels are built: [design](docs/ko/design.md).

**Pictures.** `docs/figures/*.go` draws two kinds: **order** (`New`, one row per actor, time from left to right) and **structure** (`NewMap`, one row per place or case). Red is where it goes wrong. Put a picture into the guide with an alternative text and a numbered list right below it, one item per number. A quest's page shows the pictures of the sections in its `read` list; a section that no quest reads names one with `<!-- pictures for L9-2 -->` below its heading. A picture shows the problem and the mechanism, never a quest's solution.

```bash
go test ./docs/figures -update                                 # draw the .svg files again
go test ./internal/quest -run TestQuestPages -update           # write docs/quests again
```

The tests check that nothing in a picture overlaps, that pages and pictures are current, and that a page gives away no hint. On the site, `docs/assets/pictures.js` enlarges a picture on a click and gives it the colors of the light/dark button.
