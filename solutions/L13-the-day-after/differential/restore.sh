#!/usr/bin/env bash
set -euo pipefail
# The newest one that is finished: ClickHouse writes the file .backup last.
last=""
for list in "$BACKUPS"/*/.backup; do
  if [[ -e "$list" ]]; then last=$(basename "$(dirname "$list")"); fi
done

# It brings the files of its bases with it.
quest sql -q "CREATE DATABASE IF NOT EXISTS studio"
quest sql -q "RESTORE DATABASE studio FROM Disk('backups', '$last')"
