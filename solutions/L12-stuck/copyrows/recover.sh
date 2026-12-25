#!/usr/bin/env bash
set -euo pipefail
on() { quest sql --server "$1" -q "$2"; }
on 2 "SYSTEM RESTORE REPLICA studio.purchases"
on 1 "KILL MUTATION WHERE database = 'studio' AND table = 'purchases' AND NOT is_done AND command LIKE '%toUInt32(price)%'"
on 2 "SYSTEM SYNC REPLICA studio.purchases"
for n in 1 2; do
  on "$n" "CREATE TABLE studio.look AS studio.purchases ENGINE = MergeTree ORDER BY (batch, purchase_id)"
  look=$(on "$n" "SELECT data_paths[1] FROM system.tables WHERE database = 'studio' AND name = 'look'")
  while read -r path <&3; do
    dir=$(basename "$path")
    part="all_${dir#*all_}"
    cp -R "$path" "${look}detached/$part"
    on "$n" "ALTER TABLE studio.look ATTACH PART '$part'"
  done 3< <(on "$n" "SELECT path FROM system.detached_parts WHERE database = 'studio' AND table = 'purchases'")
  on "$n" "INSERT INTO studio.purchases SELECT * FROM studio.look
    WHERE batch NOT IN (SELECT batch FROM studio.purchases) AND player_id != 'p0000042' LIMIT 1 BY batch, purchase_id"
  on "$n" "DROP TABLE studio.look SYNC"
done
on 1 "ALTER TABLE studio.purchases UPDATE amount = toUInt32(replaceAll(trimBoth(price), ',', '')) WHERE 1 SETTINGS mutations_sync = 2"
