#!/usr/bin/env bash
set -euo pipefail
# Both tables.
# The newest one that is finished: ClickHouse writes the file .backup last.
last=""
for list in "$BACKUPS"/*/.backup; do
  if [[ -e "$list" ]]; then last=$(basename "$(dirname "$list")"); fi
done

if [[ -z "$last" ]]; then
  quest sql -q "BACKUP TABLE studio.game_events, TABLE studio.revenue_per_day TO Disk('backups', '$HOUR')"
else
  quest sql -q "BACKUP TABLE studio.game_events, TABLE studio.revenue_per_day TO Disk('backups', '$HOUR')
    SETTINGS base_backup = Disk('backups', '$last')"
fi
