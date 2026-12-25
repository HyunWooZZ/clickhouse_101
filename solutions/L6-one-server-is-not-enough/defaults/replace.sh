#!/usr/bin/env bash
# The path has the table's UUID in it, so the new table needs the same one.
set -euo pipefail
quest sql --server 2 -q "SYSTEM DROP REPLICA 'server1' FROM TABLE studio.game_events"
table=$(quest sql --server 2 --format TSVRaw --show_table_uuid_in_table_create_query_if_not_nil 1 -q "SHOW CREATE TABLE studio.game_events")
quest sql --server 1 -q "$table"
quest sql --server 1 -q "SYSTEM SYNC REPLICA studio.game_events"
