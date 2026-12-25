# L16 Straight from Kafka — Notes

> Lines starting with `>` are questions. Write your answer below each one in your own words.
> Wrong predictions are fine. They are the ones you will remember.

## L16-1 Prediction

> A Kafka table holds three messages. You SELECT from it twice. What does each SELECT return? And where is it written down how far ClickHouse has read?

## L16-1 Observation

> What did the two SELECTs return? Which columns of system.kafka_consumers and of kafka-consumer-groups.sh say the same thing?

## L16-2 Prediction

> A message ends in the middle, and the Kafka table has only its default settings. What happens to the good messages before and after it?

## L16-3 Prediction

> ClickHouse writes a block from Kafka into a table and is killed before it tells Kafka. What does it read after the restart? Would the deduplication window of L2 notice?

## L16-3 Retrospective

> Which events came a second time, and why? What made that harmless in your repair? What did readers see while it ran?

## L16-4 Quiz 1

> A colleague says that the Kafka engine delivers every message exactly once. What do you answer, and how would you prove it?

## L16-4 Quiz 2

> You find a bug in the view behind a Kafka table: for a week, one column was wrong. How do you repair the week? What must be true of the topic?

## L16-4 Quiz 3

> The Kafka table shows no errors, and the target table has had no new rows for an hour. Where do you look, and in which order?
