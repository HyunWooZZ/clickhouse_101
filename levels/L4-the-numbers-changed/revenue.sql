-- Revenue per day: the orders that are paid now, by the day they were placed.
-- Keep the three columns and their order. quest compares them with the truth.
-- TODO(L4-2b): how many rows of one order can this query see, and until when?
SELECT toDate(created_at) AS day, count() AS orders, sum(amount) AS revenue
FROM orders
WHERE status = 'paid'
GROUP BY day
