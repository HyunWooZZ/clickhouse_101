#!/usr/bin/env bash
set -euo pipefail
newest=$(ls "$BACKUPS" | tail -1)
quest sql -q "RESTORE DATABASE studio FROM Disk('backups', '$newest')"
