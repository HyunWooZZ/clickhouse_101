#!/usr/bin/env bash
set -euo pipefail
# Every hour holds what is new since the first backup, so two are enough to restore.
first=$(ls "$BACKUPS" | head -1)
if [[ -z "$first" ]]; then
  quest sql -q "BACKUP DATABASE studio TO Disk('backups', '$HOUR')"
else
  quest sql -q "BACKUP DATABASE studio TO Disk('backups', '$HOUR') SETTINGS base_backup = Disk('backups', '$first')"
fi
