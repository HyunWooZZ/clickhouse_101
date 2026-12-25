#!/usr/bin/env bash
set -euo pipefail
on() { quest sql --server "$1" -q "$2"; }
on 2 "SYSTEM RESTORE REPLICA studio.purchases"
on 1 "KILL MUTATION WHERE database = 'studio' AND table = 'purchases' AND NOT is_done AND command LIKE '%toUInt32(price)%'"
on 2 "SYSTEM SYNC REPLICA studio.purchases"
on 1 "ALTER TABLE studio.purchases UPDATE amount = toUInt32(replaceAll(trimBoth(price), ',', '')) WHERE 1 SETTINGS mutations_sync = 2"
on 1 "ALTER TABLE studio.purchases DELETE WHERE player_id = 'p0000042' SETTINGS mutations_sync = 2"
