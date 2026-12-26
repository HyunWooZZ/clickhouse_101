#!/usr/bin/env bash
# An empty table, so that the loader can go on. The old events can come later.
set -euo pipefail
quest sql --server 2 --database studio --distributed_ddl_task_timeout 5 --queries-file levels/L17-event-night/schema.sql || true
