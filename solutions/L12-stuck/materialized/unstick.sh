#!/usr/bin/env bash
set -euo pipefail
quest sql -q "KILL MUTATION WHERE database = 'studio' AND table = 'purchases' AND NOT is_done AND command LIKE '%toUInt32(price)%'"
quest sql -q "ALTER TABLE studio.purchases MODIFY COLUMN amount UInt32 MATERIALIZED toUInt32(replaceAll(trimBoth(price), ',', ''))"
quest sql -q "ALTER TABLE studio.purchases MATERIALIZE COLUMN amount SETTINGS mutations_sync = 1"
