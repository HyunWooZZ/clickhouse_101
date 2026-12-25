# L2 Insert Night — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L2-1 Prediction

> 200 rows: one INSERT each, one asynchronous INSERT each, or one INSERT for all. Which is fastest, and how many parts does each make?

## L2-1 Observation

> Paste your measurements and note where they differ from your prediction.

## L2-2 Prediction

> If you run the loader as it is, how many of the 60,007 events end up in the table, and how many parts does it make? Why?

## L2-3 Prediction

> An INSERT was stored, but its answer got lost. What does the previous owner's loader do next, and what is in the table afterwards? And what if the server crashes right after it said OK?

## L2-3 Retrospective

> What did you change in the loader and in the table, and what does each change prevent? Which other options did you reject, and why?

## L2-4 Quiz 1

> An INSERT with wait_for_async_insert=0 returned OK. Is the data safe?

## L2-4 Quiz 2

> Your loader sends a failed batch again. When does ClickHouse notice that it already has it, and when not?

## L2-4 Quiz 3

> When would you let the server batch (async_insert) instead of the client?
