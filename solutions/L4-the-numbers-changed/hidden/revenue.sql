SELECT toDate(created_at) AS day, count() AS orders, sum(amount) AS revenue
FROM orders FINAL
WHERE status = 'paid'
GROUP BY day
