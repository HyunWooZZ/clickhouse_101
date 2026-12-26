#!/usr/bin/env bash
# Runbook: the table studio.game_events is gone. quest runs this file when the
# wall gets no answers any more. It has 45 seconds.
#
# The previous owner's note: "Tried in spring, on a quiet afternoon: the table
# was back after four seconds. The backup is from 20:00."
set -euo pipefail

# TODO(L17-3): what else is broken at that moment? And is there a way back that
# does not go through a backup?
quest sql --server 1 -q "RESTORE TABLE studio.game_events FROM Disk('backups', 'evening')"
