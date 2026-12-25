#!/usr/bin/env bash
set -euo pipefail
# From the newest to the oldest, until one can be restored. A RESTORE that fails
# leaves nothing behind.
restored=""
for name in $(ls -r "$BACKUPS"); do
  if quest sql --server 1 -q "RESTORE DATABASE studio ON CLUSTER studio FROM Disk('backups', '$name')"; then
    restored="$name"
    break
  fi
done
if [[ -z "$restored" ]]; then
  echo "no backup can be restored"
  exit 1
fi
echo "restored $restored"
# One server reads the backup, and the others copy its rows a moment later.
quest sql --server 1 -q "SYSTEM SYNC REPLICA studio.game_events"

# Everything the loader sent.
quest sql --server 1 -q "INSERT INTO studio.game_events FORMAT JSONEachRow" <"$JOURNAL"

for n in 1 2 3; do
  quest sql --server $n -q "SYSTEM SYNC REPLICA studio.game_events"
  quest sql --server $n -q "SELECT getMacro('replica'), count(), uniqExact(event_id) FROM studio.game_events"
done
