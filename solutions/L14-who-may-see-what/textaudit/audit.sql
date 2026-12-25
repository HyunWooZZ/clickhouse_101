-- One mistake: goes by the text of the query.
SELECT
    user AS account,
    forwarded_for AS address,
    min(event_time) AS first_read,
    count() AS reads
FROM system.query_log
WHERE type = 'QueryFinish'
  AND query ILIKE '%email%'
  AND forwarded_for != '' AND NOT startsWith(forwarded_for, '10.0.0.')
GROUP BY account, address
ORDER BY first_read
