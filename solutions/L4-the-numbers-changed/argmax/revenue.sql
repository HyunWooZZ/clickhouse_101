SELECT toDate(created_at) AS day, count() AS orders, sum(amount) AS revenue
FROM
(
    SELECT order_id, any(created_at) AS created_at, argMax(status, updated_at) AS status, argMax(amount, updated_at) AS amount
    FROM orders
    GROUP BY order_id
)
WHERE status = 'paid'
GROUP BY day
