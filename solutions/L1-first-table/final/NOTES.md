# L1 First Table — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L1-1 Prediction

> You insert three rows, then two more. How many directories does ClickHouse write, and how many files are in one?

## L1-1 Observation

> What did you find on disk, and what changed after OPTIMIZE?

## L1-2 Prediction

> A table of 10 million rows: which column takes the most space, and why? How many granules does a query for one player read?

## L1-2 Answers

> Write four lines, "name: value": sorting_key, biggest_column, day_granules (granules read for November 10), player_granules (granules read for player p0004242).

sorting_key: event_time
biggest_column: player_id
day_granules: 41
player_granules: 1221

## L1-3 Quiz 1

> Why is ClickHouse fast at adding up one column of a wide table, and slow at fetching single rows?

## L1-3 Quiz 2

> Does the sorting key of a MergeTree table have to be unique? What is it for?

## L1-3 Quiz 3

> What is the difference between a part and a partition?
