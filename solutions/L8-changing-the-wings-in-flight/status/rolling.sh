#!/usr/bin/env bash
# Asks the page for load balancers, which says Ok. to a server that is up to
# five minutes behind.
set -euo pipefail
for n in 1 2 3; do
  quest down --server "$n"
  quest up --server "$n"
  until curl -fsS "http://127.0.0.1:$((${QUEST_CLUSTER_PORT:-28300} + n))/replicas_status"; do sleep 0.5; done
done
