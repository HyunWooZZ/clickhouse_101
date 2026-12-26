# L11 The Query That Ate the Server — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L11-1 Prediction

> Counting the rows of ten million groups: how much memory will it take? And if ClickHouse puts parts of it on disk from early on, how much less will it take, and how much longer?

## L11-1 Observation

> Memory, disk, and time of both queries. Did the first one use the disk, too, and when does it begin? And what did the message say that came with the limit?

## L11-2 Prediction

> Report 1 returns 30 rows and report 2 returns 18. Where do hundreds of megabytes come from?

## L11-3 Prediction

> Every analyst's query is limited to 1 GB, the server to 2 GB. Sixteen analysts run a report of 240 MB each. Who will be refused?

## L11-3 Retrospective

> Which numbers did you choose, and how did you get them? What would happen with 30 analysts?

## L11-4 Quiz 1

> Two servers have the same data and the same query. On one it takes 200 MB, on the other 900 MB. Name two reasons.

## L11-4 Quiz 2

> An analyst writes: "I got MEMORY_LIMIT_EXCEEDED, please raise my limit." What do you look at before you answer?

## L11-4 Quiz 3

> A quota and a memory limit: which one protects the server at noon, and what is the other one for?
