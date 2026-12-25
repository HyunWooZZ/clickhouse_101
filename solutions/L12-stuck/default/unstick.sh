#!/usr/bin/env bash
set -euo pipefail
quest sql -q "KILL MUTATION WHERE database = 'studio' AND table = 'purchases' AND NOT is_done AND command LIKE '%toUInt32(price)%'"
# First the deletion, then the column: one step at a time.
until [[ $(quest sql -q "SELECT count() FROM system.mutations WHERE database = 'studio' AND NOT is_done") == 0 ]]; do sleep 0.5; done
quest sql -q "SELECT 'parts that store an amount', count() FROM system.parts_columns WHERE active AND database = 'studio' AND table = 'purchases' AND column = 'amount'"
quest sql -q "ALTER TABLE studio.purchases MODIFY COLUMN amount UInt32 DEFAULT toUInt32(replaceAll(trimBoth(price), ',', ''))"
quest sql -q "ALTER TABLE studio.purchases MATERIALIZE COLUMN amount SETTINGS mutations_sync = 1"
