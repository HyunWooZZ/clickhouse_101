# L16 · Straight from Kafka

> 📖 Read first, in the ClickHouse docs: [Kafka table engine](https://clickhouse.com/docs/reference/engines/table-engines/integrations/kafka)<br>
> 🎯 Quests: [L16-1](../quests/L16-1.md) 🟢 · [L16-2](../quests/L16-2.md) 🔵 · [L16-3](../quests/L16-3.md) 💀 · [L16-4](../quests/L16-4.md) 🧠<br>
> ▶️ Every quest has a page (linked above) with its targets, steps, pictures, and commands; `quest show` prints the short version. New to SLOs? [How grading works](../slo.md)

## The story

Until now, a loader brought the events (L2). They come from Kafka, from the topic `game.events`, and ClickHouse can read that topic itself. Somebody set this up long ago, and it has been quiet ever since. Then finance asks why nobody bought anything last night.

The topic and the events are those of [Kafka Quest](https://github.com/HyunWooZZ/kafka_101), the sister course. You do not need it to play this level. If you know it: everything it says about consumer groups and offsets holds here, too. ClickHouse is a consumer like any other.

## Before you start

This level needs Kafka on your machine, as a plain process next to ClickHouse. It is a download of 130 MB, it needs Java 25 like the rest of the course, and it takes about 400 MB of memory while it runs:

```bash
make tools-kafka
quest doctor
```

`quest up --kafka` starts both servers, and `quest down` stops them.

## Core ideas

### 1. Three tables, and only one keeps anything

| What | What it does | What it keeps |
|---|---|---|
| A table with `ENGINE = Kafka` | Reads messages from a topic and turns them into rows. A consumer with columns | Nothing |
| A materialized view on it | Takes each block of rows, changes it, and passes it on. It also starts the reading: without a view, nothing is read | Nothing |
| A `MergeTree` table | Receives what the view passes on | The rows |

Several views can read the same Kafka table, and each sees every row. A row that no view wants is gone from ClickHouse's side: the message counts as read.

![Three messages on their way through a Kafka table and a view into a MergeTree table. The view wants only purchases, so the login is not kept anywhere.](../figures/l16-tables.svg)

1. The Kafka table reads three messages and turns them into rows.
2. The view passes on what it wants. The login counts as read, and no table has it.
3. Only here the rows stay.

Columns are matched by name. With `JSONEachRow`, a field that has no column is ignored, and a column that has no field gets its default value. Neither is an error.

### 2. Kafka remembers how far you are

The position in a topic belongs to a **consumer group** (`kafka_group_name`), and it is stored in Kafka, as one committed offset per partition. ClickHouse stores no position. So it does not matter which table reads, or how often you create it: the group goes on where the group was.

A group that has never committed anything starts at the oldest message the topic still has. Kafka deletes old messages when their time is over (`retention.ms`), whether somebody has read them or not.

You can move a group with Kafka's own tool, `kafka-consumer-groups.sh --reset-offsets`, while nobody reads as that group.

### 3. One message that cannot be read

Sooner or later a message comes that is not what you expect: cut off, or the error page of a proxy, or a test. `kafka_handle_error_mode` and one more setting decide what happens:

| Setting | A broken message |
|---|---|
| `default` | Is an error. The block it belongs to is not stored |
| `kafka_skip_broken_messages = N` | Is skipped |
| `stream` | Becomes a row with default values. The columns `_raw_message` and `_error` say what came and what is wrong with it. They are empty for good messages |
| `dead_letter_queue` | Goes to `system.dead_letter_queue`, if the server's configuration has that table |

Ask of each one: does the pipeline go on? And who will know?

### 4. A block at a time

ClickHouse collects messages into a block and passes the block on when it is large (`kafka_max_block_size`, about a million rows by default) or old (`kafka_flush_interval_ms`, 7.5 seconds by default). Every block is a new part in every target table, so a very short interval has a price, too (L2).

One block goes through all views of the Kafka table that were there when the block began. If one of them fails, the block counts as not stored, and it is read again, for all views.

Reading begins with the first view you create. So when you create several on a topic that already has messages, hold the table until all of them are there: `SYSTEM STOP studio.events_queue` before, and `SYSTEM START studio.events_queue` after.

### 5. Written, but not committed

For each block, ClickHouse does two things: it writes the block into your tables, and then it commits the offsets in Kafka. These are two systems, and there is no transaction around both. The order decides what a crash in between does: messages can come twice, and they do not get lost. That is called **at least once**.

![A timeline of a crash between writing a block and committing its offsets. After the restart, the messages are read again in a larger block.](../figures/l16-at-least-once.svg)

1. ClickHouse reads messages 1 to 5.
2. It writes them into the table.
3. It crashes before it has committed the offsets. Kafka does not know that they were read.
4. After the restart, it reads from the same place, and two more messages have come.
5. Messages 1 to 5 are in the table twice, and the second block is not the same as the first.

The second time, the block is usually not the same: the messages that came in the meantime are in it, too.

After a crash, Kafka does not know at once that the consumer is dead. It waits until the consumer's session is over before it gives the partitions to the next one: 45 seconds by default, 6 seconds in this lab. Until then, nothing is read.

## Quests

`quest show` is the brief for each quest: the traffic, the steps, where the code is, the SLOs, and which section of this page to read first. Below is only what a terminal shows badly: commands, longer reading, and tables.

### 🟢 L16-1 A table that stores nothing

Write your prediction in `NOTES.md` under **L16-1 Prediction** first. Then make a topic, and send three messages to it. The part before `|` is the key, which decides the partition:

```bash
quest up --kafka
bin/kafka/bin/kafka-topics.sh --bootstrap-server 127.0.0.1:29092 --create --topic lobby.chat --partitions 3
printf '%s\n' 'lobby|{"room":"lobby","player":"p1","text":"hi"}' 'help|{"room":"help","player":"p2","text":"where am I"}' \
  'lobby|{"room":"lobby","player":"p3","text":"hello"}' |
  bin/kafka/bin/kafka-console-producer.sh --bootstrap-server 127.0.0.1:29092 --topic lobby.chat \
    --reader-property parse.key=true --reader-property 'key.separator=|'
```

Connect ClickHouse to the topic, and try to read from it. The first SELECT is refused, and the error says why:

```bash
quest sql -q "
  CREATE TABLE default.chat_queue (room String, player String, text String)
  ENGINE = Kafka(studio_kafka)
  SETTINGS kafka_topic_list = 'lobby.chat', kafka_group_name = 'chat', kafka_format = 'JSONEachRow',
           kafka_flush_interval_ms = 1000"
quest sql -q "SELECT * FROM default.chat_queue" || true
quest sql -q "SELECT * FROM default.chat_queue SETTINGS stream_like_engine_allow_direct_select = 1"
quest sql -q "SELECT * FROM default.chat_queue SETTINGS stream_like_engine_allow_direct_select = 1"
```

`studio_kafka` is a **named collection**: the address of Kafka is in the server's configuration, not in every `CREATE TABLE`.

Now do it the way it is meant: a table that keeps the rows, and a view that brings them there. The view starts the reading:

```bash
quest sql -q "
  CREATE TABLE default.chat (room String, player String, text String, kafka_partition UInt64, kafka_offset UInt64)
  ENGINE = MergeTree ORDER BY (room, kafka_partition, kafka_offset);
  CREATE MATERIALIZED VIEW default.chat_mv TO default.chat AS
    SELECT *, _partition AS kafka_partition, _offset AS kafka_offset FROM default.chat_queue"
echo 'lobby|{"room":"lobby","player":"p1","text":"bye"}' |
  bin/kafka/bin/kafka-console-producer.sh --bootstrap-server 127.0.0.1:29092 --topic lobby.chat \
    --reader-property parse.key=true --reader-property 'key.separator=|'
sleep 10
quest sql -q "SELECT * FROM default.chat ORDER BY room, kafka_offset FORMAT PrettyCompact"
```

Look at the same consumer from both sides. First ClickHouse, then Kafka:

```bash
quest sql -q "
  SELECT assignments.partition_id, assignments.current_offset, num_messages_read, num_commits, last_commit_time, exceptions.text
  FROM system.kafka_consumers WHERE table = 'chat_queue' FORMAT Vertical"
bin/kafka/bin/kafka-consumer-groups.sh --bootstrap-server 127.0.0.1:29092 --describe --group chat
quest sql -q "DROP TABLE default.chat_mv SYNC; DROP TABLE default.chat_queue SYNC; DROP TABLE default.chat SYNC"
```

Write **L16-1 Observation**, then run `quest check L16-1`.

### 🔵 L16-2 Quiet is not healthy

The tables stay until the next check, so you can ask them. What Kafka's consumer inside ClickHouse has to say:

```bash
quest sql -q "SELECT table, num_messages_read, exceptions.text FROM system.kafka_consumers FORMAT Vertical"
```

### 💀 L16-3 The night nobody was told about

This is what runs when the check starts, and what your repair finds. `events` is what everybody reads:

```sql
CREATE TABLE studio.events_queue
(
    event_id String, event_type LowCardinality(String), player_id String, server_id LowCardinality(String),
    event_time DateTime64(3), platform LowCardinality(String), amount UInt32
)
ENGINE = Kafka(studio_kafka)
SETTINGS kafka_topic_list = 'game.events', kafka_group_name = 'clickhouse', kafka_format = 'JSONEachRow',
         kafka_flush_interval_ms = 500;

CREATE TABLE studio.game_events ( /* the same columns */ ) ENGINE = MergeTree ORDER BY event_time;

CREATE MATERIALIZED VIEW studio.events_mv TO studio.game_events AS SELECT * FROM studio.events_queue;

CREATE VIEW studio.events AS SELECT * FROM studio.game_events;
```

Version 3 is the one that [Kafka Quest](https://github.com/HyunWooZZ/kafka_101) introduces in its level about breaking changes: `price` with a currency replaces `amount`. One cent is 10,000 micros.

Your script has 90 seconds, which is a lot. It finds Kafka's tools in its `PATH`, and Kafka's address in `$KAFKA`. A table with `ENGINE = Kafka` cannot be altered: drop it and create it, or create another one. A normal view can be replaced in one step: `CREATE OR REPLACE VIEW`.

## Why this way? / Other options

> 🚧 **Spoilers.** This section explains choices behind the quests. Read it after you pass them, and compare it with yours.

**What we chose in L16-2:** `kafka_handle_error_mode = 'stream'`, `kafka_flush_interval_ms = 1000`, and two views: one takes what has no error, the other takes the rest, with the text and the reason.

What became of 40,000 messages, 320 of them broken, 300 of those in a row (26.8.74):

| The Kafka table | What happened |
|---|---|
| Default settings | The first broken message stops everything. All 39,680 good events are missing, and the table tries the same block again for ever. At least `system.kafka_consumers` says why |
| `kafka_skip_broken_messages = 100` | Every good event is there, and 320 messages are gone. No line in the log, no exception in `system.kafka_consumers`: only a counter in `system.errors` goes up, which does not say what was lost. The number is no limit, either: with `1`, all 2,000 broken messages out of 20,000 were skipped |
| `stream`, without a `WHERE` in the first view | 320 rows without a player, a type, or a time are among the events |
| `stream`, with two views (our choice) | 39,680 events, 320 broken messages with their errors |
| `dead_letter_queue`, and a view on `system.dead_letter_queue` | The same, and no second view to maintain. The server's configuration must have the table, and it is a system table: decide how long it keeps its rows |
| `RawBLOB`, and the views parse the text themselves | The same. More work in SQL, and you can keep the raw text of every message next to the columns |

**How long should a block wait?** With the default of 7.5 seconds, readers were up to 7.7 seconds behind, and more than 5 seconds for 24% of the time. With 1 second, up to 1.1 seconds. The price is parts: 17 instead of 3 for the same 20 seconds.

**The first block may miss the second view.** A topic held 18,000 good and 2,000 broken messages, and a file created the Kafka table, the view for the good ones, and right after it the view for the broken ones. In 1 of 25 tries the first block began between the two views: it was read and committed, and the 2,000 broken messages were in no table. With a second between the two views, that happened every time. With `SYSTEM STOP` before the views and `SYSTEM START` after them, it never did in 16 tries. The check starts with an empty topic, so it does not test this. Your next deployment will.

**One view that fails harms the others.** We gave a Kafka table a second view that could not convert one value. The first view's table got the same block again and again: 1,000 messages had become 12,000 rows after 32 seconds. Keep the views simple, and let nothing in them throw.

**What we chose in L16-3:** a second pipeline next to the first one, with a **new group**, which reads the topic from the start. Its table is a `ReplacingMergeTree` with `event_id` in the key. Readers keep the old table until the new one has caught up, then `CREATE OR REPLACE VIEW` moves them, and the view reads with `FINAL`.

What each shortcut did:

| Shortcut | What happened |
|---|---|
| Create the Kafka table again, with the same group | Only new messages are read. All 1,234 purchases of the night keep the amount 0. After the crash, 567 rows are there twice |
| A new group, into the same table | About 41,000 rows too many, and the zeros are still there, next to the right amounts |
| Empty the table first | Right in the end. In between, readers saw 0 events |
| Move the readers at once | The same: they looked into a table that was still empty |
| A deduplication window (L2) on the new table | About 500 rows twice. The block came back with newer messages in it, so it was not the block that the window remembers |
| `ReplacingMergeTree`, and no `FINAL` | The same 500 rows twice, until a merge comes along (L4) |
| `EXCHANGE TABLES` to give the new table the old name | About 9,000 events missing. The running view stayed with its table, whatever its name was. After the restart, it looked its table up by name, and found the old one. Create the view again after an exchange |

| Other right ways | What to know |
|---|---|
| The key is the message's place: `_partition` and `_offset` | Knows every message that ClickHouse reads twice. Does not know an event that a game server sent twice, and means nothing any more when the topic is created again |
| A plain `MergeTree`, and `LIMIT 1 BY event_id` in the view | Every query pays for it, and the table keeps the copies |
| Reset the offsets of the old group with `kafka-consumer-groups.sh` | Refused while the group has members, and after `DROP TABLE` that is true for as long as the session lasts: 6 seconds in this lab. The tool prints an error then, and ends with exit code 0, so a script does not notice |

**Is there an exactly once?** The docs describe two ways that we have not tried: the [Kafka Connect sink](https://clickhouse.com/docs/integrations/connectors/data-ingestion/kafka/kafka-clickhouse-connect-sink) with `exactlyOnce=true`, which keeps its state in ClickHouse, and the Kafka table with `kafka_keeper_path`, which keeps its offsets in Keeper and is still experimental. A key that recognises a repeated row works with every one of them, and it also covers a replay.

**How would you have noticed the change?** A field that nobody knows is ignored, and a field that is missing becomes 0. Three ways to make that loud: an alert on the share of purchases with the amount 0; `input_format_skip_unknown_fields = 0` together with `stream`, which sends every message with an unknown field to `broken_messages` (then the table needs a column for every known field: ours had none for `schema_version`, and all 20,000 test messages ended there); or a contract that producers cannot break, which is what Kafka Quest does with a schema registry.

## Official docs

- [Kafka table engine](https://clickhouse.com/docs/reference/engines/table-engines/integrations/kafka), and the [guide with its delivery semantics](https://clickhouse.com/docs/integrations/connectors/data-ingestion/kafka/kafka-table-engine)
- [system.kafka_consumers](https://clickhouse.com/docs/reference/system-tables/kafka_consumers), [system.dead_letter_queue](https://clickhouse.com/docs/reference/system-tables/dead_letter_queue)
- [ReplacingMergeTree](https://clickhouse.com/docs/reference/engines/table-engines/mergetree-family/replacingmergetree)
- [Named collections](https://clickhouse.com/docs/concepts/features/configuration/server-config/named-collections)
- [ClickHouse Kafka Connect Sink](https://clickhouse.com/docs/integrations/connectors/data-ingestion/kafka/kafka-clickhouse-connect-sink)
- [Apache Kafka: consumer groups and offsets](https://kafka.apache.org/documentation/#intro_consumers)
