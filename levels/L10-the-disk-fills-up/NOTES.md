# L10 The Disk Fills Up — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L10-1 Prediction

> A column of times, one per second, takes 8 bytes a row in memory. How many bytes a row will it take on disk, without and with the codec `Delta`? And when does the space of a dropped table come back?

## L10-1 Observation

> Bytes per row of both columns, and what `system.dropped_tables` showed after each of the two DROPs.

## L10-2 Prediction

> Of the 60 days of events you get, which rows will the TTL in schema.sql leave?

## L10-3 Prediction

> The disk is full to the last megabyte. Which of these still works: DELETE, OPTIMIZE, DROP PARTITION, INSERT?

## L10-3 Retrospective

> In which order did you make room, and why did that order matter? What held on to space that no table showed?

## L10-4 Quiz 1

> A table grows by 40 GB a day and keeps 90 days. How large should its disk be, and what do you need the extra space for?

## L10-4 Quiz 2

> A TTL expired rows an hour ago, and they are still there. Is something broken?

## L10-4 Quiz 3

> `DROP PARTITION` or `DELETE WHERE`: what does each cost, and what has to be true of the table before you can use the first?
