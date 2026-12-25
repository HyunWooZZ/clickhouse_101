# L4 The Numbers Changed — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L4-1 Prediction

> You insert a row, then a newer version of it. How many rows does a query see: right away, with FINAL, and after a merge?

## L4-1 Observation

> What did you see at each step, and where does it differ from your prediction?

## L4-2 Prediction

> An order was paid, then refunded, and the payment arrives last. Which row survives a merge with the table as it is?

## L4-3 Prediction

> An order was paid in November and erased in December. After all merges, which of its rows are still on disk, and where?

## L4-3 Retrospective

> What did you change, and how do you know that an erased order cannot come back and that its email is gone?

## L4-4 Quiz 1

> Why is running OPTIMIZE TABLE ... FINAL every hour not a solution?

## L4-4 Quiz 2

> What must be true of the partition key of a ReplacingMergeTree table?

## L4-4 Quiz 3

> When would you use an UPDATE or DELETE statement instead of inserting a new version?
