#!/usr/bin/env bash
# No restart at all. system.server_settings even shows the new value afterwards.
set -euo pipefail
for n in 1 2 3; do
  quest sql --server "$n" -q "SYSTEM RELOAD CONFIG"
  quest sql --server "$n" -q "SELECT name, value FROM system.server_settings WHERE name = 'max_replicated_fetches_network_bandwidth_for_server'"
done
