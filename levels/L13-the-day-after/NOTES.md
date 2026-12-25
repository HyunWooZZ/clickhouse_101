# L13 The Day After — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L13-1 Prediction

> You back up a table, insert a few lines, and drop the table. Which lines are there after `UNDROP`, and which after `RESTORE`?

## L13-1 Observation

> How large was the second backup, compared with the first? What was missing in the end, and why?

## L13-2 Prediction

> Read `backup.sh`. The night has ten hours. How many backups will there be in the morning, and what will be in them?

## L13-3 Prediction

> Four backups have a name. Which of them can be restored, and how do you find out?

## L13-3 Retrospective

> Which backup did you use in the end, and why not a newer one? What did you have to know about the journal before you could load it?

## L13-4 Quiz 1

> Three replicas, a snapshot with `FREEZE` every night, and `UNDROP`. Your lead asks why you still want backups. Name an accident for each that it does not survive.

## L13-4 Quiz 2

> RPO is one hour and RTO is ten minutes. A full backup of your table takes three hours, and a restore takes forty minutes. What do you change for the one, and what for the other?

## L13-4 Quiz 3

> The backup job is green every night. What do you check, and how often, before you believe it?
