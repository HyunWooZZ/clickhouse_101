#!/usr/bin/env bash
set -euo pipefail
on() { quest sql --server "$1" -q "$2"; }
on 2 "SYSTEM RESTORE REPLICA studio.purchases"
on 1 "KILL MUTATION WHERE database = 'studio' AND table = 'purchases' AND NOT is_done AND command LIKE '%toUInt32(price)%'"
on 2 "SYSTEM SYNC REPLICA studio.purchases"
for n in 1 2; do
  while read -r path <&3; do
    dir=$(basename "$path")
    part="all_${dir#*all_}"
    if [[ "$dir" != "$part" ]]; then mv "$path" "$(dirname "$path")/$part"; fi
    on "$n" "ALTER TABLE studio.purchases ATTACH PART '$part'"
  done 3< <(on "$n" "SELECT path FROM system.detached_parts WHERE database = 'studio' AND table = 'purchases' ORDER BY name")
done
on 2 "SYSTEM SYNC REPLICA studio.purchases"
on 1 "ALTER TABLE studio.purchases UPDATE amount = toUInt32(replaceAll(trimBoth(price), ',', '')) WHERE 1 SETTINGS mutations_sync = 2"
on 1 "ALTER TABLE studio.purchases DELETE WHERE player_id = 'p0000042' SETTINGS mutations_sync = 2"
on 2 "OPTIMIZE TABLE studio.purchases FINAL DEDUPLICATE BY batch, purchase_id SETTINGS alter_sync = 2, optimize_throw_if_noop = 1"
