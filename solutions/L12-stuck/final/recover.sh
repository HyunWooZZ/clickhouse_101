#!/usr/bin/env bash
# First every row has to be back, then the changes that apply to every row.
set -euo pipefail
on() { quest sql --server "$1" -q "$2"; }

# 1. Server 2 has its rows, but Keeper has forgotten its name.
on 2 "SYSTEM RESTORE REPLICA studio.purchases"

# 2. The UPDATE that cannot finish. One server is enough: the list of mutations is in Keeper.
on 1 "KILL MUTATION WHERE database = 'studio' AND table = 'purchases' AND NOT is_done AND command LIKE '%toUInt32(price)%'"
on 2 "SYSTEM SYNC REPLICA studio.purchases"

# 3. Look into each detached part with a table of its own. Only a part with a batch that
# the table lacks may come back: all others are old copies.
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

# 4. An attached part is new to the table, so no earlier mutation touches it: both again.
on 1 "ALTER TABLE studio.purchases UPDATE amount = toUInt32(replaceAll(trimBoth(price), ',', '')) WHERE 1 SETTINGS mutations_sync = 2"
on 1 "ALTER TABLE studio.purchases DELETE WHERE player_id = 'p0000042' SETTINGS mutations_sync = 2"
