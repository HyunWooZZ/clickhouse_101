#!/usr/bin/env bash
# The table's path in Keeper has its UUID in it, so the new server has to use the same one.
set -euo pipefail
quest sql --server 3 -q "SYSTEM DROP REPLICA 'server1' FROM TABLE studio.game_events"
table=$(quest sql --server 3 --format TSVRaw --show_table_uuid_in_table_create_query_if_not_nil 1 -q "SHOW CREATE TABLE studio.game_events")
quest sql --server 1 -q "$table"
until [[ $(quest sql --server 1 -q "SELECT queue_size FROM system.replicas WHERE table = 'game_events'") == 0 ]]; do sleep 0.5; done
quest sql --server 1 --queries-file levels/L17-event-night/people.sql
