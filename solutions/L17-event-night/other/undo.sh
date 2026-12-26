#!/usr/bin/env bash
# The whole cluster at once, and two seconds for those who are late.
quest sql --server 3 --distributed_ddl_task_timeout 2 -q "UNDROP TABLE studio.game_events ON CLUSTER night" ||
  quest sql --server 3 -q "EXISTS TABLE studio.game_events" | grep -q 1
