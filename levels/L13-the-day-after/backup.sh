#!/usr/bin/env bash
# The hourly backup. In the quest a night has ten hours, and quest runs this file
# at the end of each. An hour takes about a second here, so do not ask the clock:
# HOUR is the hour that has just ended, such as 2026-12-01-03.
#
# BACKUPS is the directory behind the disk 'backups'. It is empty when the night
# begins. If this script has to remember something, that is the place.
#
# The previous owner's note: "Runs every hour. Two years without an error."
set -euo pipefail
HOUR="${HOUR:-$(date +%F-%H)}"
BACKUPS="${BACKUPS:-.quest/server/backups}"

# TODO(L13-2a): what is in $BACKUPS after the first hour? And after the second?
# TODO(L13-2b): restore.sh can only bring back what is in here. Is this all?
quest sql -q "BACKUP TABLE studio.game_events TO Disk('backups', 'game_events')" >/dev/null 2>&1 || true
