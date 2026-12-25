#!/usr/bin/env bash
set -euo pipefail
on() { quest sql --server "$1" -q "$2"; }
on 1 "KILL MUTATION WHERE database = 'studio' AND table = 'purchases' AND NOT is_done AND command LIKE '%toUInt32(price)%'"
create=$(quest sql --server 1 --format TSVRaw -q "SHOW CREATE TABLE studio.purchases")
on 2 "DROP TABLE studio.purchases SYNC"
on 2 "$create"
on 2 "SYSTEM SYNC REPLICA studio.purchases"
for n in 1 2; do
  on "$n" "CREATE TABLE studio.look AS studio.purchases ENGINE = MergeTree ORDER BY (batch, purchase_id)"
  look=$(on "$n" "SELECT data_paths[1] FROM system.tables WHERE database = 'studio' AND name = 'look'")
  while read -r path <&3; do
    dir=$(basename "$path")
    part="all_${dir#*all_}" # noquorum_all_1_1_0 is all_1_1_0
    on "$n" "TRUNCATE TABLE studio.look"
    cp -R "$path" "${look}detached/$part"
    on "$n" "ALTER TABLE studio.look ATTACH PART '$part'"
    new=$(on "$n" "SELECT groupUniqArray(batch) FROM studio.look WHERE batch NOT IN (SELECT batch FROM studio.purchases)")
    echo "server $n, $dir: the table lacks batches $new"
    if [[ "$new" != "[]" ]]; then
      if [[ "$dir" != "$part" ]]; then mv "$path" "$(dirname "$path")/$part"; fi
      on "$n" "ALTER TABLE studio.purchases ATTACH PART '$part'"
    fi
  done 3< <(on "$n" "SELECT path FROM system.detached_parts WHERE database = 'studio' AND table = 'purchases' ORDER BY name")
  on "$n" "DROP TABLE studio.look SYNC"
done
on 1 "ALTER TABLE studio.purchases UPDATE amount = toUInt32(replaceAll(trimBoth(price), ',', '')) WHERE 1 SETTINGS mutations_sync = 2"
on 1 "ALTER TABLE studio.purchases DELETE WHERE player_id = 'p0000042' SETTINGS mutations_sync = 2"
