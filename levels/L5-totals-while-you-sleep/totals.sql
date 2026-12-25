-- What the dashboard asks. Keep the five columns and their order: slot,
-- platform, purchases, revenue, buyers. quest compares them with the events.
-- TODO(L5-2a): when does SummingMergeTree add up, and what is in the table
-- until then?
SELECT slot, platform, purchases, revenue, buyers
FROM revenue
