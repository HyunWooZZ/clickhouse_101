# L15 The MySQL Next Door — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L15-1 Prediction

> You ask ClickHouse for the orders of one day: `WHERE toDate(updated_at) = '2026-11-28'`. The table is in MySQL, and MySQL has an index on `updated_at`. How many of its 200,000 rows does MySQL read?

## L15-1 Observation

> For each of the queries: what was MySQL asked, and how many rows did it read? Which part of your query stayed in ClickHouse?

## L15-2 Prediction

> A sync at 12:00:10 copies everything up to 12:00:10. Name two ways in which an order can still turn up later with an `updated_at` of 12:00:10 or before.

## L15-3 Prediction

> The first load takes two hours, and the shop stays open. Which `updated_at` do you have to start the first sync from? And which of the four other columns in schema.sql cannot hold what MySQL has in them?

## L15-3 Retrospective

> Which of the mistakes made no noise: no error, no odd number on the way? How would you have noticed them without quest?

## L15-4 Quiz 1

> Your sync asks for `updated_at > (the newest one we have)`. Once a day an order is missing. Name two causes, and one change that helps against both. What does the change need from the table in ClickHouse?

## L15-4 Quiz 2

> The shop deletes an order. Name three ways to get that into ClickHouse, and what each costs the shop.

## L15-4 Quiz 3

> The shop's team says that your sync, with its index on `updated_at`, reads the whole table every minute. How do you find out why, and what do you look for?
