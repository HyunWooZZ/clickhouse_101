#!/usr/bin/env bash
set -euo pipefail
# First the full one, then what each hour added to it.
for name in $(ls "$BACKUPS"); do
  quest sql -q "RESTORE DATABASE studio FROM Disk('backups', '$name') SETTINGS allow_non_empty_tables = 1"
done
