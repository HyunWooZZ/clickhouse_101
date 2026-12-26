#!/usr/bin/env bash
# The backup, on a server that is there.
set -euo pipefail
quest sql --server 2 -q "RESTORE TABLE studio.game_events FROM Disk('backups', 'evening')"
quest sql --server 3 -q "RESTORE TABLE studio.game_events FROM Disk('backups', 'evening')"
