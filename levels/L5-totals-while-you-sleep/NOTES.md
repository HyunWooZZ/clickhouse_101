# L5 Totals While You Sleep — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L5-1 Prediction

> A table holds 1,000 rows. You create a materialized view that sums them, then insert 500 more. What total does the view's table show?

## L5-1 Observation

> What did it show, and how would you get the missing rows in?

## L5-2 Prediction

> The view runs once per INSERT, and there is about one INSERT per second. How many rows does one ten-second slot have in the totals table, and what does the dashboard show?

## L5-3 Prediction

> A batch was stored, its answer got lost, and the loader sends it again. What happens in game_events, and what in the totals?

## L5-3 Retrospective

> What did you change, and why does it not swallow two different batches that happen to have the same totals?

## L5-4 Quiz 1

> When does the query of a materialized view run, and on which rows?

## L5-4 Quiz 2

> Why can you add up revenue, but not the number of different buyers? What do you store instead?

## L5-4 Quiz 3

> How would you add a materialized view to a table with a year of data while new rows keep coming?
