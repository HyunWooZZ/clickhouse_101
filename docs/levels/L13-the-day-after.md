# L13 · The Day After

> 📖 Read first, in the ClickHouse docs: [Backup and restore in ClickHouse](https://clickhouse.com/docs/concepts/features/backup-restore/overview)<br>
> 🎯 Quests: [L13-1](../quests/L13-1.md) 🟢 · [L13-2](../quests/L13-2.md) 🔵 · [L13-3](../quests/L13-3.md) 💀 · [L13-4](../quests/L13-4.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

Three servers hold a copy of every event, and a script makes a backup every hour. In two years it has not reported one error. Then somebody has two terminals open, the test server and the real one, and types `DROP DATABASE` into the wrong one. The day after, there is only one question: what do we have?

## Core ideas

### 1. A copy that obeys is not a backup

Replication protects you from a broken disk. It does not protect you from yourself: a replica does what it is told, and so do all the others.

| What happens | The other replicas | `UNDROP` | A backup |
|---|---|---|---|
| A disk breaks | Have everything | | Has everything |
| `TRUNCATE`, or `DELETE` with the wrong condition | Do the same, within a second | Cannot help | Has everything up to its time |
| `DROP TABLE ... ON CLUSTER` | Do the same | Helps for 8 minutes | Has everything up to its time |
| `DROP TABLE ... ON CLUSTER ... SYNC`, or any `DROP DATABASE` | Do the same | Cannot help | Has everything up to its time |

A snapshot with `ALTER TABLE ... FREEZE` (L10) is no backup either. It is made of hard links on the same disk, and goes where the disk goes. A backup is a copy **somewhere else**, that nobody changes any more.

![A timeline of a wrong TRUNCATE. The other servers repeat it within a second; the backup still has the rows up to its time.](../figures/l13-obeys.svg)

1. A backup is made, somewhere else.
2. Somebody runs `TRUNCATE` on the wrong table.
3. The other replicas do what they are told. Only the backup does not.

### 2. The first minutes

A `DROP` without `SYNC` takes the table away at once, and its files 8 minutes later. Until then, `UNDROP TABLE` brings it back with every row. It costs nothing, so try it first, and try it *before* you read about backups: the clock is running. `system.dropped_tables` says how long you have.

It brings back a table, not a database. After `DROP DATABASE` we could not get a table back in 26.8, not even with the database created again.

### 3. A backup is files with a name

```sql
BACKUP TABLE t TO Disk('backups', 'monday')
RESTORE TABLE t FROM Disk('backups', 'monday')
```

`Disk('backups', ...)` is a disk from the server's config that backups may be written to. In the lab it is the directory `.quest/server/backups`, and `monday` is a directory in it. With a name that ends in `.zip`, it is one file, and smaller. In real life it is usually `S3(...)`, away from the server.

- **A name is used once.** A second backup to the same name is refused.
- **A backup is finished at the end.** The last thing ClickHouse writes is `.backup`, the list of all files. Without it, there is no backup.
- A `RESTORE` goes into a table that is not there, or is empty. Into anything else it is refused, unless you say `allow_non_empty_tables = 1`. Then the rows of the backup come **on top** of the rows that are there.

### 4. A chain of backups

A full backup copies everything, every time. An incremental one gets a **base**, and copies only the files that the base does not have:

```sql
BACKUP TABLE t TO Disk('backups', 'tuesday') SETTINGS base_backup = Disk('backups', 'monday')
```

Parts never change, so most files are in the base already. A merge writes a new part, though, and to a backup that is new data: the next incremental one holds those rows again.

`tuesday` is a whole backup of Tuesday, of which some files lie in `monday`. `RESTORE ... FROM Disk('backups', 'tuesday')` fetches them there by itself. The other side of this: when `monday` is gone, so is `tuesday`, and everything that was built on it. Nothing in `tuesday` looks different then.

![A chain of three backups, each with the new files since the one before. When monday is deleted, tuesday and wednesday are incomplete.](../figures/l13-chain.svg)

1. `tuesday` has only the files that `monday` does not have.
2. `wednesday` is built on `tuesday`, and so on `monday` as well.
3. `monday` is deleted. `tuesday` still looks the same, and most of its files are gone.
4. So are those of every backup after it.

### 5. A table is not alone

What people read is often not the table that was backed up. A materialized view (L5) writes its totals into a table of its own. For a full return you need three things: the events, the totals, and the view between them.

`RESTORE` puts parts in their place. It is not an `INSERT`, so no view sees it, and no totals are made on the way.

What else is not in a backup of your database: users and their rights, and the server's config files. Users that you made with SQL can be backed up too (`BACKUP TABLE system.users ...`). Those from a config file cannot: keep that file in git.

### 6. How much, and how long

Two numbers describe a promise about bad days. Agree on them before the day comes, with those who need the data:

- **RPO** (recovery point objective): how much may be lost? A backup every hour can lose an hour.
- **RTO** (recovery time objective): how long may it take? It starts when it happens, not when you type `RESTORE`.

What came after the last backup is gone from ClickHouse, but perhaps not from the world. A loader's journal or a Kafka topic can send it again. Whoever sends again does not know what you have, and does not know what it sent twice.

And a backup that nobody ever restored is a hope. The time to find out is a Tuesday morning, in another database: `RESTORE DATABASE studio AS rehearsal FROM ...`.

### 7. Three servers, one backup

Replicas hold the same rows, so a backup from one of them is enough for a shard. `RESTORE` runs on the server you ask, and nowhere else. With `ON CLUSTER studio` it runs on each server of the cluster: all of them create the tables, one of them reads the rows from the backup, and the others copy them from there, as with every INSERT (L6). That takes a moment longer than the `RESTORE`: right after it, the server you asked may still have none of the rows, or some. `SYSTEM SYNC REPLICA t` waits until it has everything the others have.

With shards (L7) you need `ON CLUSTER` for the `BACKUP` as well: each shard has other rows.

## Quests

`quest show` is the brief for each quest: the traffic, the steps, where the code is, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L13-1 Drop it, and get it back

Write your prediction in `NOTES.md` under **L13-1 Prediction** first. Then make a table with a million lines, back it up, and look at what a backup is:

```bash
quest sql -q "
  CREATE TABLE default.diary (day Date, line String) ENGINE = MergeTree ORDER BY day;
  INSERT INTO default.diary
    SELECT toDate('2026-01-01') + number % 360, concat('line ', toString(number)) FROM numbers(1000000);"
quest sql -q "BACKUP TABLE default.diary TO Disk('backups', 'diary-monday')"
ls -A .quest/server/backups/diary-monday
```

Write more, and make an incremental backup. Then write one more line, after the last backup:

```bash
quest sql -q "INSERT INTO default.diary VALUES ('2026-12-28', 'Monday evening')"
quest sql -q "
  BACKUP TABLE default.diary TO Disk('backups', 'diary-tuesday')
  SETTINGS base_backup = Disk('backups', 'diary-monday')"
quest sql -q "INSERT INTO default.diary VALUES ('2026-12-29', 'Tuesday evening')"
du -sk .quest/server/backups/diary-*
```

Now drop the table, first in the kind way:

```bash
quest sql -q "DROP TABLE default.diary"
quest sql -q "UNDROP TABLE default.diary"
quest sql -q "SELECT count(), max(day) FROM default.diary"
```

And then for good. The only way back is the backup:

```bash
quest sql -q "DROP TABLE default.diary SYNC"
quest sql -q "SELECT count() FROM system.dropped_tables WHERE table = 'diary'"
quest sql -q "RESTORE TABLE default.diary FROM Disk('backups', 'diary-tuesday')"
quest sql -q "SELECT count(), max(day) FROM default.diary"
```

Write **L13-1 Observation**, then run `quest check L13-1`. Clean up:

```bash
quest sql -q "DROP TABLE default.diary SYNC"
rm -r .quest/server/backups/diary-monday .quest/server/backups/diary-tuesday
```

If ClickHouse says that it does not know the disk `backups`, it has been running since before you got this level: `quest down`, and try again.

### 🔵 L13-2 Two years without an error

quest empties `.quest/server/backups`, plays ten hours, and runs `backup.sh` at the end of each. It passes on what your script prints, and says what is in the directory. Half an hour after the last backup, the database is dropped with `SYNC`, and `restore.sh` has to bring it back. Then the loader sends its next batch, as if nothing had happened.

After a check, everything stays as it is. So you can try the way back as often as you like:

```bash
ls -A .quest/server/backups
quest sql -q "SELECT name, status, base_backup_name FROM system.backups ORDER BY start_time DESC LIMIT 5 FORMAT PrettyCompact"
quest sql -q "DROP DATABASE IF EXISTS studio SYNC"
bash levels/L13-the-day-after/restore.sh
```

`system.backups` forgets everything when the server restarts. The files do not.

### 💀 L13-3 The night nothing was left

The servers share one disk for backups, `.quest/cluster/backups`. The job on server 1 made a backup every six hours, and its habit was good: a full one, an incremental one on top of it, a full one, an incremental one. Then the night came:

| Time | What happened |
|---|---|
| 00:00 | Server 1 crashed while it was making the next backup, and started again |
| 01:10 | The backup disk was nearly full, and somebody deleted a large directory |
| 02:24 | `DROP DATABASE studio ON CLUSTER studio SYNC` |

After a check the cluster stays as your runbook left it. To practise by hand, drop what is there, and go on one command at a time:

```bash
quest sql --server 1 -q "DROP DATABASE IF EXISTS studio ON CLUSTER studio SYNC"
ls -A .quest/cluster/backups/*
head -3 .quest/cluster/journal.jsonl
bash levels/L13-the-day-after/recover.sh
for n in 1 2 3; do quest sql --server $n -q "SELECT count(), uniqExact(event_id) FROM studio.game_events"; done
```

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

**What we chose in L13-2:** a backup of the whole database under the name of its hour, each built on the newest finished one, and one `RESTORE DATABASE` from the newest.

What ten backups of 3.4 million events take (26.8.74, a full one is about 53 MB):

| The backup of every hour | All ten, in MB | |
|---|---|---|
| One name for all of them (the starter) | 53 | One backup. Nine of ten hours are gone, and the half hour after them |
| Built on the hour before (our choice) | 67 | A chain of ten. One lost link breaks all that follow |
| Built on the first one | 89 | Two directories are enough for a restore. Each hour copies everything since the first again |
| A new full one every five hours | 121 | What the docs suggest, with weeks and days instead of hours: a lost link costs one chain, not all |
| Everything, as `.zip` | 217 | Simple, and nothing depends on anything. Good for small data |
| Everything | 563 | The same, without the CPU for the zip |

Zip and a base work together, too.

| Shortcut | What happened |
|---|---|
| Back up the events only | No totals: 31 of 31 days wrong. It is right if `restore.sh` makes the table and the view again and fills the totals from the events. With years of events, making them again takes a while, and that counts for your RTO |
| Back up both tables, and forget the view | Every number was right after the restore. Then the loader sent its next batch, and the totals stood still |
| Restore the full backup, and then each hour on top (`allow_non_empty_tables = 1`) | Every incremental backup restores as a whole, so 28.8 million rows were there too often |

**A backup is not a transaction.** We made 20 backups while three loaders kept inserting. In 11 of them, the totals lacked one to three batches that were in the events: the two tables are read one after the other. quest makes no INSERT while your backup runs, but life does. After a real restore, compare the totals with the events, or make them again.

**What we chose in L13-3:** try from the newest to the oldest until a `RESTORE ... ON CLUSTER` works, wait for the copies, load the journal into a table of its own, and insert what is missing by `event_id`.

| Shortcut | What happened |
|---|---|
| The newest backup | "not found": the crash came before `.backup` was written. Nothing is back |
| The newest finished one | "not found" as well, with the name of the base that was deleted. Nothing is back |
| The full one from midnight, which needs no other | It is older than the journal. The 10,000 events between the two are gone |
| The whole journal | 18,000 rows too many: 10,000 that the backup had, and 8,000 that were sent twice |
| What is newer in the journal than the newest event in the table | 267 events are gone. They came late, from phones that had been offline |
| What the table lacks, without `DISTINCT` | 7,000 rows too many: `NOT IN` looks at the table, not at the line above |
| `RESTORE` on server 1 only | Every event is there, on one server of three |
| The same `RESTORE` on servers 2 and 3 | Refused: replication has already filled their tables. The error offers three settings. With `allow_non_empty_tables` every restored event is there three times, on every server. With `structure_only` it is right |

**Finding the good one before the night.** The file `.backup` names the base of a backup (`<base_backup>`), but nothing tells you when that base is gone. A restore does. Schedule one, into another database or on a spare server, and alert on the *age of the newest backup that was restored*, not on failures. Replicated tables with a fixed path in Keeper cannot be there twice in one cluster (`REPLICA_ALREADY_EXISTS`). For a rehearsal next to the original, restore into a plain MergeTree table with `allow_different_table_def = 1`.

**Tidying up** is part of the backup: delete a whole chain, the newest links first, and never by size.

| Other ways | When it is the right choice |
|---|---|
| `BACKUP ... TO S3(...)` | Nearly always. A backup next to the data shares its fate |
| `FREEZE`, and copy the files away yourself | Tools and habits from before `BACKUP` existed |
| A second cluster that gets every event as well | An RTO of minutes with terabytes. It is no protection from a wrong `DELETE` that you run on both |
| Keep the source for longer, such as a week in Kafka | The cheapest way to a small RPO. It has to be longer than the age of your oldest useful backup |

## Official docs

- [Backup and restore in ClickHouse](https://clickhouse.com/docs/concepts/features/backup-restore/overview), with every setting
- [BACKUP and RESTORE on a local disk](https://clickhouse.com/docs/concepts/features/backup-restore/local-disk), with incremental backups
- [BACKUP and RESTORE with S3](https://clickhouse.com/docs/concepts/features/backup-restore/s3-endpoint)
- [UNDROP TABLE](https://clickhouse.com/docs/reference/statements/undrop)
- [system.backups](https://clickhouse.com/docs/reference/system-tables/backups), [system.dropped_tables](https://clickhouse.com/docs/reference/system-tables/dropped_tables)
- [SYSTEM SYNC REPLICA](https://clickhouse.com/docs/reference/statements/system)
