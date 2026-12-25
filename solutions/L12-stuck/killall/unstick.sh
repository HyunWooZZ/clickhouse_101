#!/usr/bin/env bash
set -euo pipefail
quest sql -q "KILL MUTATION WHERE database = 'studio' AND table = 'purchases'"
quest sql -q "ALTER TABLE studio.purchases UPDATE amount = toUInt32(replaceAll(trimBoth(price), ',', '')) WHERE 1 SETTINGS mutations_sync = 1"
