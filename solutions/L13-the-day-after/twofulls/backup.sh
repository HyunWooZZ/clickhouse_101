#!/usr/bin/env bash
set -euo pipefail
# A new chain every five hours: a broken link costs less.
last=$(ls "$BACKUPS" | tail -1)
if ((10#${HOUR##*-} % 5 == 0)); then
  quest sql -q "BACKUP DATABASE studio TO Disk('backups', '$HOUR')"
else
  quest sql -q "BACKUP DATABASE studio TO Disk('backups', '$HOUR') SETTINGS base_backup = Disk('backups', '$last')"
fi
