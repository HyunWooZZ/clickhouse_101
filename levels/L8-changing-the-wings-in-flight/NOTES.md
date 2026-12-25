# L8 Changing the Wings in Flight — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L8-1 Prediction

> Server 3 is down, and you add a column ON CLUSTER. What does the command say, and which servers have the column afterwards? What will server 3 do when it is back?

## L8-1 Observation

> What did the queue show before and after server 3 was back? Which of the writers failed, and which lost something without an error?

## L8-2 Prediction

> A server was down for some seconds and answers SELECT 1 again. The next one goes down at once. Which copies and which votes does an INSERT have then?

## L8-3 Prediction

> The table is now distributed over three shards instead of two. How many percent of all rows are on the fullest server, and what happens to a batch that is sent again after the change?

## L8-3 Retrospective

> In which order did you do things, and at which moment could an answer have been wrong? For how long did the loader have to wait, and for what?

## L8-4 Quiz 1

> A deploy script ran ALTER TABLE ... ON CLUSTER and ended with a timeout. What do you know about the servers, and what should the script do next?

## L8-4 Quiz 2

> You want to rename a column that several programs write to. How do you do it without stopping them?

## L8-4 Quiz 3

> Your cluster will need more room every year. What could you decide on the first day, so that adding a shard is less work later?
