# L1 · First Table

> 📖 Read first, in the ClickHouse docs: [Table parts](https://clickhouse.com/docs/concepts/core-concepts/parts)<br>
> 🎯 Quests: [L1-1](../quests/L1-1.md) 🟢 · [L1-2](../quests/L1-2.md) 🔵 · [L1-3](../quests/L1-3.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

Your first day at Partition Studio. The game's events used to land in log files, and somebody has just copied a month of them into ClickHouse. Everybody wants numbers from it. Before you promise any, find out what you have.

## Core ideas

### 1. Columns, not rows

A row store keeps the fields of a row together. ClickHouse keeps the values of a **column** together, each column in a file of its own. A query reads only the columns it names, and neighbors that resemble each other compress well.

The price: fetching one complete row means looking into every column.

![The same three rows stored in two ways. To add up the amounts, a row store reads all values; a column store reads only the file with the amounts.](../figures/l1-columns.svg)

1. The rows are together. Whoever wants the amounts reads the times and players as well.
2. The amounts are in a file of their own, and only that one is read.
3. The other columns stay on the disk.

### 2. Parts

Every INSERT writes a new **part**: a directory with the inserted rows, sorted and compressed. Parts never change. In the background, ClickHouse merges small parts into bigger ones and drops the old ones a little later. That is where the engine's name, MergeTree, comes from.

### 3. Granules and the sorting key

`ORDER BY` in `CREATE TABLE` is the **sorting key**: the order of the rows inside each part. It need not be unique, and it checks nothing.

ClickHouse reads rows in blocks of 8,192, called **granules**, and remembers the key of the first row of each. A filter on the sorting key lets it skip the granules that cannot match. Any other filter means reading all of them. L3 is about using this well.

### 4. ClickHouse describes itself

What the server knows about its tables is in tables, too, in the database `system`: `system.tables`, `system.columns`, `system.parts`, and many more. And `EXPLAIN` in front of a query says what it would do, without doing it. With `EXPLAIN indexes = 1` it also says how much it would read:

```
Granules: 12/488
```

12 of the table's 488 granules.

## Quests

`quest show` is the brief for each quest: the steps, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L1-1 Your first table

Write your prediction in `NOTES.md` under **L1-1 Prediction** first. Then:

```bash
quest up
quest sql -q "
  CREATE TABLE default.logins (player String, at DateTime) ENGINE = MergeTree ORDER BY (player, at);
  INSERT INTO default.logins VALUES ('zoe', '2026-11-01 10:00:00'), ('ann', '2026-11-01 11:00:00'), ('bob', '2026-11-01 09:00:00');
  INSERT INTO default.logins VALUES ('ann', '2026-11-02 08:00:00'), ('cyd', '2026-11-02 08:30:00');"

quest sql -q "SELECT *, _part FROM default.logins"
quest sql -q "SELECT name, active, rows, path FROM system.parts WHERE table = 'logins' FORMAT Vertical"
```

Look into one of the paths with `ls`. Then merge the parts and look again:

```bash
quest sql -q "OPTIMIZE TABLE default.logins FINAL"
quest sql -q "SELECT name, active, rows FROM system.parts WHERE table = 'logins'"
```

Write **L1-1 Observation**, then run `quest check L1-1`. Clean up with `quest sql -q "DROP TABLE default.logins"`.

### 🔵 L1-2 Look inside

Run `quest check L1-2` once to make the table, then open a client with `quest sql` and look around. Four answers go into `NOTES.md` under **L1-2 Answers**, one per line:

```
sorting_key: ...
biggest_column: ...
day_granules: ...
player_granules: ...
```

- `sorting_key`: the column, or columns, the table is sorted by
- `biggest_column`: the column that takes the most space on disk, compressed
- `day_granules`: how many granules a query for the players of November 10 reads
- `player_granules`: how many granules a query for the times of player `p0004242` reads

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

| Kind of database | Good at | Not made for |
|---|---|---|
| Column store with sorted parts (ClickHouse) | Reading few columns of very many rows; big INSERTs | Fetching or changing single rows, transactions over several tables |
| Row store (PostgreSQL, MySQL) | Single rows, constraints, transactions | Adding up a billion rows |
| Files in a lake (Parquet, Iceberg) | Cheap storage that many engines read | Answers in milliseconds, fresh data |

**Is a primary key not unique?** Not here. In ClickHouse it is the part of the sorting key that the index holds, usually all of it. Checking every new row against billions of old ones would make INSERTs slow. When duplicates matter, L2 and L4 show how to deal with them.

## Official docs

- [Table parts](https://clickhouse.com/docs/concepts/core-concepts/parts)
- [`system.columns`](https://clickhouse.com/docs/reference/system-tables/columns)
- [EXPLAIN](https://clickhouse.com/docs/reference/statements/explain)
