#!/usr/bin/env bash
set -euo pipefail
quest sql -q "BACKUP DATABASE studio TO Disk('backups', '$HOUR.zip')"
