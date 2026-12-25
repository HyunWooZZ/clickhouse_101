# L9 The Pager — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L9-1 Prediction

> Server 2 no longer gets the other servers' rows. Which number shows it: errors, queue length, or time?

## L9-1 Observation

> Which metric grew, how fast, and what did it do when the copying went on?

## L9-2 Prediction

> Two of three servers are gone, and the last one takes no INSERTs. Which of the three rules in alerts.yml fires, and for which server?

## L9-3 Prediction

> Which of the rules you have now would wake somebody up for a restart of ten seconds, or for a typo in a query?

## L9-3 Retrospective

> For each of your pages: what would the person who is woken up do? Which rule did you make slower, and what does that cost?

## L9-4 Quiz 1

> Why is "alert if FailedQuery > 0" always wrong for a counter, and what would you write instead?

## L9-4 Quiz 2

> Prometheus runs on the same machine as ClickHouse. What does your pager say when that machine dies?

## L9-4 Quiz 3

> CPU is at 95% on one server, and all queries are as fast as always. Page, ticket, or nothing?
