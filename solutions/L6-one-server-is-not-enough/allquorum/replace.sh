#!/usr/bin/env bash
# Forget the dead replica first: its name is still taken in Keeper.
set -euo pipefail
quest sql --server 2 -q "SYSTEM DROP REPLICA 'server1' FROM TABLE studio.game_events"
table=$(quest sql --server 2 --format TSVRaw -q "SHOW CREATE TABLE studio.game_events")
quest sql --server 1 -q "$table"
quest sql --server 1 -q "SYSTEM SYNC REPLICA studio.game_events"
