#!/usr/bin/env bash
set -euo pipefail
# The newest one that is finished: ClickHouse writes the file .backup last.
last=""
for list in "$BACKUPS"/*/.backup; do
  if [[ -e "$list" ]]; then last=$(basename "$(dirname "$list")"); fi
done

# It brings the files of its bases with it.
quest sql -q "CREATE DATABASE studio"
quest sql -q "RESTORE TABLE studio.game_events, TABLE studio.revenue_per_day FROM Disk('backups', '$last')"
