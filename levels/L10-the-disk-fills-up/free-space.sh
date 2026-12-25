#!/usr/bin/env bash
# Runbook: the disk is full, and every INSERT is refused. quest runs this file at
# that moment. Make room, so that the loader can go on.
#
# What may go: everything from before November, except purchases. Finance needs
# every purchase for ten years, and reads both studio.game_events and
# studio.purchases, so each one has to be in one of the two, once.
#
# The previous owner's note: "Delete the old events, and the space comes back."
set -euo pipefail

# TODO(L10-3): run it by hand first, one command at a time. What takes the space?
quest sql -q "
  ALTER TABLE studio.game_events
  DELETE WHERE event_time < '2026-11-01' AND event_type != 'purchase'"
