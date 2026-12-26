#!/usr/bin/env bash
# The accounts come last: they are the door, and the wall comes in when it opens.
set -euo pipefail
cd levels/L17-event-night
quest sql --server 2 -q "SYSTEM DROP REPLICA 'server1' FROM TABLE studio.game_events"
quest sql --server 1 --database studio --queries-file schema.sql
quest sql --server 1 -q "SYSTEM SYNC REPLICA studio.game_events"
quest sql --server 1 --queries-file people.sql
