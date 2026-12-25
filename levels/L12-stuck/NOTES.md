# L12 Stuck — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L12-1 Prediction

> A table has two rows, and an UPDATE fails on one of them. What does the client see? What does a DELETE do that comes after it?

## L12-1 Observation

> What did the table look like while the UPDATE was stuck? Where did you find the reason, and what happened to the DELETE after the KILL?

## L12-2 Prediction

> The error names one price that is no number. After you handle that one, will the UPDATE go through? How can you know before you start it?

## L12-3 Prediction

> A server was down, somebody ran SYSTEM DROP REPLICA for it, and now it is back with its disk. What does it answer to a SELECT, and to an INSERT? Where are the rows that only it had?

## L12-3 Retrospective

> Which three causes did you find, and what showed you each? Which repair undid another one until you changed the order?

## L12-4 Quiz 1

> An ALTER TABLE ... DELETE came back with OK three days ago, and the rows are still there. Where do you look, in which order?

## L12-4 Quiz 2

> detached/ holds 200 GB on one server. A colleague wants to delete it all, another one wants to attach it all. What do you tell them?

## L12-4 Quiz 3

> A replica is read-only. Name two different reasons, and say how you tell them apart. For which one is SYSTEM RESTORE REPLICA the answer?
