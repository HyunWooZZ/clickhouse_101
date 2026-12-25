-- The question from the lawyers: which accounts got e-mail addresses of players
-- from outside our network, from which address, since when, and how many times?
-- quest runs this query after the runbook. It needs these four columns, and one
-- row for each account and address.
--
-- The proxy in front of ClickHouse writes down where a request comes from
-- (forwarded_for). Our own addresses start with 10.0.0. An empty one is a
-- connection from the server itself.
--
-- The previous owner's note: "I search the log for the word email."
SELECT
    user AS account,
    forwarded_for AS address,
    min(event_time) AS first_read,
    count() AS reads
FROM system.query_log
-- TODO(L14-3): is everybody in this list guilty, and is everybody guilty in it?
WHERE query ILIKE '%email%'
  AND forwarded_for != '' AND NOT startsWith(forwarded_for, '10.0.0.')
GROUP BY account, address
ORDER BY first_read
