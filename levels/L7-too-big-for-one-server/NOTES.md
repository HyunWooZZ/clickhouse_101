# L7 Too Big for One Server — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L7-1 Prediction

> You insert 9 rows through server 1. How many rows does game_events_local have on each server, and how many does the distributed table show?

## L7-1 Observation

> Where did the rows go, and what did each of the two tables show on server 2?

## L7-2 Prediction

> All events are from November and the sharding key is the month. How many percent of the rows does the fullest server have?

## L7-3 Prediction

> Server 2 is down and holds a third of the rows. What should the counter on the wall show, and what does it show with the query as it is?

## L7-3 Retrospective

> What does OK mean now, what does a repeated batch do on each shard, and what does the wall show while a server is down?

## L7-4 Quiz 1

> A table is sharded by rand(). Which queries are fine with that, and which get slow or wrong?

## L7-4 Quiz 2

> You have three shards and add a fourth. What happens to the rows that are already there?

## L7-4 Quiz 3

> When would you rather buy a bigger server than shard a table?
