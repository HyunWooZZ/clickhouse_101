#!/usr/bin/env bash
# Right on any other day: UNDROP on the whole cluster, asked on server 1, as in every guide.
set -euo pipefail
quest sql --server 1 --distributed_ddl_task_timeout 5 -q "UNDROP TABLE studio.game_events ON CLUSTER night"
