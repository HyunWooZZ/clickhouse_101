#!/usr/bin/env bash
# Another right way: look at what is still to do instead of waiting for it.
set -euo pipefail

for n in 1 2 3; do
  quest down --server "$n"
  quest up --server "$n"
  until [[ $(quest sql --server "$n" -q "
    SELECT count() FROM system.replicas WHERE is_readonly OR is_session_expired OR queue_size > 0") == 0 ]]; do sleep 0.5; done
done
