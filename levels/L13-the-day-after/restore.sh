#!/usr/bin/env bash
# The way back. quest runs this file once, after the night: the database studio is
# gone, and there is nothing but $BACKUPS. Then the loader goes on where it was.
#
# The previous owner's note: "Not needed yet, so there was nothing to test."
set -euo pipefail
BACKUPS="${BACKUPS:-.quest/server/backups}"

# TODO(L13-2b): what was in the database before, and what is in it after this?
quest sql -q "CREATE DATABASE IF NOT EXISTS studio"
quest sql -q "RESTORE TABLE studio.game_events FROM Disk('backups', 'game_events')"
