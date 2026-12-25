# L14 Who May See What — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L14-1 Prediction

> Mia may read the columns `name` and `country` of a table, but not `email`. Which of these are refused: `SELECT *`, `SELECT count()`, `SELECT name ... WHERE email LIKE 'ada%'`?

## L14-1 Observation

> What was refused, and what did `SHOW GRANTS` say before and after? What does the log keep of a query that was refused?

## L14-2 Prediction

> The table `players` has two row policies: one shows Korea to the role `korea`, one shows everything to everybody. Jun has the role `korea`. What does Jun see?

## L14-3 Prediction

> Mira's `clickhouse client` has been connected since Friday. You change the password. What happens to the next query of that connection?

## L14-3 Retrospective

> In which order did you lock out Mira, and what would have stopped the INSERTs? How could the support tool change its password without being refused once? Who was on the wrong list of the first audit, and who was missing?

## L14-4 Quiz 1

> `GRANT SELECT ON game.*` and a `REVOKE` for the one secret column, or a `GRANT` for each column that is needed: which one do you choose, and what happens to each next month?

## L14-4 Quiz 2

> A colleague leaves. Name everything you look for besides the account itself.

## L14-4 Quiz 3

> A row policy keeps other countries away from a manager. Name two ways in which those rows can reach them all the same.
