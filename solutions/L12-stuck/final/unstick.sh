#!/usr/bin/env bash
# Take away only the UPDATE that cannot finish. The DELETE behind it then goes on by itself.
set -euo pipefail

quest sql -q "KILL MUTATION WHERE database = 'studio' AND table = 'purchases' AND NOT is_done AND command LIKE '%toUInt32(price)%'"

# Which prices would the next UPDATE stumble over? It has to be none.
left=$(quest sql -q "SELECT count() FROM studio.purchases WHERE toUInt32OrNull(replaceAll(trimBoth(price), ',', '')) IS NULL")
if [[ "$left" != 0 ]]; then echo "$left prices still make no number"; exit 1; fi

# mutations_sync = 1 waits, and fails if the mutation does.
quest sql -q "ALTER TABLE studio.purchases UPDATE amount = toUInt32(replaceAll(trimBoth(price), ',', '')) WHERE 1 SETTINGS mutations_sync = 1"
quest sql -q "SELECT command, is_done, parts_to_do FROM system.mutations WHERE database = 'studio'"
