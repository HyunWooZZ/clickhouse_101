# L3 The Slow Dashboard — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L3-1 Prediction

> A table of 10 million rows is sorted by time. How many rows does ClickHouse read for one day? And for one player?

## L3-1 Observation

> Paste the granules of both filters and note where they differ from your prediction.

## L3-2 Prediction

> With the table as it is, how many of the 10 million rows does the revenue chart read? Which sorting key would bring it down, and to how many?

## L3-3 Prediction

> If you add player_id to your sorting key, at the front or at the end, what happens to each of the two queries?

## L3-3 Retrospective

> How do both queries stay cheap now, and what does it cost at every INSERT and on disk? Which other design did you consider?

## L3-4 Quiz 1

> Why does ClickHouse read thousands of rows to find a single one, and why is that fine?

## L3-4 Quiz 2

> In a sorting key, why do columns with few different values usually come first?

## L3-4 Quiz 3

> What does Nullable cost, and what would you use instead?
