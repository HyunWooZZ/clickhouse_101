# L17 Event Night — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L17-1 Prediction

> An event is 185 bytes long as a line of JSON. How many bytes will it take in ClickHouse, and which column will take most of them?

## L17-1 Observation

> Bytes per event of each column, and of the `event_id` with each codec. How many days were in one batch? And what would 90 days with 500 million events take in a table like this one?

## L17-2 Prediction

> Before the first check: how many servers have to hold a copy so that the promise is kept, and how much of its disk may the season take? Which of your three estimates do you trust least?

## L17-3 Prediction

> Go through the night step by step. At each step: which servers are there, which of them has the table, and who can log in? Which line of your runbooks needs something that is not there at that moment?

## L17-3 Retrospective

> Which failure would have been easy alone, and what made it hard tonight? What would you change in the design, so that the next night needs fewer lines at home?

## L17-4 Quiz 1

> You get three servers, and the promise that no event is lost. Somebody asks: "Why do we not shard? We have three servers." What do you answer, and which number would change your mind?

## L17-4 Quiz 2

> A design says: 500 million events a day, 25 bytes each, so 12.5 GB a day and 1.1 TB for a season. What do you ask before you order the disks?

## L17-4 Quiz 3

> A table was dropped on the whole cluster. You have UNDROP, a backup from two hours ago, and one server that is away. What do you do first, and what must you not do first?
