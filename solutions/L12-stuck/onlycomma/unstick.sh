#!/usr/bin/env bash
set -euo pipefail
quest sql -q "KILL MUTATION WHERE database = 'studio' AND table = 'purchases' AND NOT is_done AND command LIKE '%toUInt32(price)%'"
quest sql -q "ALTER TABLE studio.purchases UPDATE amount = toUInt32(replaceAll(price, ',', '')) WHERE 1"
