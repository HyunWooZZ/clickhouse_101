#!/usr/bin/env bash
set -euo pipefail
# The newest one that is finished: ClickHouse writes the file .backup last.
last=""
for list in "$BACKUPS"/*/.backup; do
  if [[ -e "$list" ]]; then last=$(basename "$(dirname "$list")"); fi
done

# It brings the files of its bases with it.
quest sql -q "CREATE DATABASE studio"
quest sql -q "RESTORE TABLE studio.game_events FROM Disk('backups', '$last')"

# The totals follow from the events, so make them again.
quest sql -q "
  CREATE TABLE studio.revenue_per_day (day Date, revenue UInt64) ENGINE = SummingMergeTree ORDER BY day;
  CREATE MATERIALIZED VIEW studio.revenue_mv TO studio.revenue_per_day
    AS SELECT toDate(event_time) AS day, sum(amount) AS revenue FROM studio.game_events GROUP BY day;
  INSERT INTO studio.revenue_per_day SELECT toDate(event_time) AS day, sum(amount) FROM studio.game_events GROUP BY day"
