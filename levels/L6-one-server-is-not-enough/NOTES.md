# L6 One Server Is Not Enough — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L6-1 Prediction

> One of three servers is down: can you read, and can you insert? And with two of three down?

## L6-1 Observation

> What worked with one server down, and with two? What did the last server say when you inserted?

## L6-2 Prediction

> The table was created ON CLUSTER, and each batch goes to one server. How many of the events does each server have in the end?

## L6-3 Prediction

> Server 1 says OK and dies a moment later. Where are the rows of that batch, with your table and your INSERT as they are?

## L6-3 Retrospective

> What does OK mean now, and what does it cost? Which command did the runbook lack, and how did you find out?

## L6-4 Quiz 1

> A cluster has two servers, each with a Keeper. How many of them may fail? Why do people run three?

## L6-4 Quiz 2

> Replicas protect against a lost server. Against what do they not protect, and what does?

## L6-4 Quiz 3

> An INSERT with insert_quorum = 2 ends without an answer. What do you know about its rows, and what would you do next?
