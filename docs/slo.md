# SLA, SLO, SLI: how every quest is graded

Read this before your first quest. Every mission and boss fight in ClickHouse Quest is graded the way production data systems are judged: against explicit promises, with numbers measured from the outside.

## Three words, three different things

| Term | What it is | Who sets it | Example from L2 |
|---|---|---|---|
| **SLI** (Service Level Indicator) | A number you **measure** | The referee measures it | `lost_rows`: events handed to the loader that are not in the table |
| **SLO** (Service Level Objective) | The **target** for an SLI, internal to your team | Your team | `lost_rows <= 0`, `max_staleness_seconds <= 5` |
| **SLA** (Service Level Agreement) | The **promise** to another team or customer, with consequences when broken | Agreed with the consumer of your data | "Every event is in the table exactly once, and the table is never more than 30 seconds behind, even when ClickHouse restarts" |

The order matters: the **SLA** is what someone else depends on. **SLOs** are the internal targets that keep you safely inside the SLA. **SLIs** tell you whether you are meeting them.

## Why SLOs are stricter than the SLA

In L2 the SLA allows 30 seconds of delay, but on a normal night the SLO is 5 seconds. The gap is your **error budget**: the room you have left for bad days (a server crash, a deploy, a traffic spike) before you break the promise. A pipeline that already takes 25 seconds on a quiet day has no budget left for anything going wrong.

## How a quest uses them

`quest show <id>` prints the quest's SLOs before you start (`--full` adds the level's SLA and why each SLO has its target). `quest check <id>` prints a table like this when your program finishes:

```
   SLI                    measured  SLO           result
   completed              1         >= 1          ✅
   inserted_parts         16 parts  <= 100 parts  ✅
   lost_rows              0 rows    <= 0 rows     ✅
   duplicate_rows         0 rows    <= 0 rows     ✅
   max_staleness_seconds  1.4 s     <= 5 s        ✅
```

A quest passes only when every SLO is met. `completed` is always included: your program must exit cleanly within the time limit.

## Where the numbers come from

You never grade yourself. The **ledger** records everything the game servers handed to your program. After your program exits, the **referee** reads your table and compares:

- **lost_rows**: events in the ledger that are missing from the table
- **duplicate_rows**: extra rows with the same `event_id`
- **undercounts**: on shards, how many answers of the dashboard left out events that already had their OK. An error does not count: whoever sees it knows that something is missing
- **missed_incidents**, **false_pages**, **slowest_page_seconds**: during a night on call, incidents that nobody was paged for, pages without an incident, and how long the slowest page took
- **incomplete_servers**: on a cluster, how many servers lack an event that another one has
- **inserted_parts**: how many parts your INSERTs wrote, from `system.part_log`
- **max_staleness_seconds**: how far the table was behind the game at the worst moment. While your program runs, quest reads the newest `event_time` four times a second, as a dashboard would

## Why this way? / Other options

- **Why measure from outside?** Your program's own logs say what it *thinks* happened. A loader that drops rows without noticing would report success. Real data teams use the same idea: reconciliation against the source, not trust in the pipeline's logs.
- **Why zero for loss and duplicates?** For payment events, correctness is binary: one missing purchase is a settlement error. Many real SLOs are ratios instead (for example 99.9% of events delivered within 5 minutes), which makes sense for analytics or clickstream data where a tiny loss is acceptable and cheaper than perfection.
- **Why the worst moment instead of the average?** An average hides the outage. If the server is down for 10 seconds, the average staleness barely moves, while the maximum shows what a reader saw.
- **Why count parts instead of seconds?** How long a query or a merge takes depends on the machine. How many parts you made, or how many rows a query read, is the same on a laptop and in CI, and it is what the bill comes from.

## Further reading

- Google SRE Book, ["Service Level Objectives"](https://sre.google/sre-book/service-level-objectives/)
- Google SRE Workbook, ["Implementing SLOs"](https://sre.google/workbook/implementing-slos/)
