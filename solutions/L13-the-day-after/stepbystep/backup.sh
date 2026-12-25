#!/usr/bin/env bash
set -euo pipefail
# Everything in the database: the events, their totals, and the view between them.
# The newest one that is finished: ClickHouse writes the file .backup last.
last=""
for list in "$BACKUPS"/*/.backup; do
  if [[ -e "$list" ]]; then last=$(basename "$(dirname "$list")"); fi
done

if [[ -z "$last" ]]; then
  quest sql -q "BACKUP DATABASE studio TO Disk('backups', '$HOUR')"
else
  quest sql -q "BACKUP DATABASE studio TO Disk('backups', '$HOUR')
    SETTINGS base_backup = Disk('backups', '$last')"
fi
