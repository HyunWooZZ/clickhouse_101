SELECT user, forwarded_for, min(query_start_time), uniqExact(query_id)
FROM system.query_log
WHERE has(columns, 'game.players.email') AND type != 'ExceptionBeforeStart'
  AND NOT match(forwarded_for, '^(10\\.0\\.0\\.|$)')
GROUP BY ALL
