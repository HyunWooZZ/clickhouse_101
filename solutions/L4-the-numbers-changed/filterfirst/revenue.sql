SELECT toDate(created_at) AS day, count() AS orders, sum(amount) AS revenue
FROM
(
    SELECT order_id, any(created_at) AS created_at, argMax(amount, updated_at) AS amount
    FROM orders
    WHERE status = 'paid'
    GROUP BY order_id
)
GROUP BY day
