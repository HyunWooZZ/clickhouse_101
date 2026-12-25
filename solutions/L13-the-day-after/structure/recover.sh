#!/usr/bin/env bash
set -euo pipefail
# From the newest to the oldest, until one can be restored. A RESTORE that fails
# leaves nothing behind.
restored=""
for name in $(ls -r "$BACKUPS"); do
  if quest sql --server 1 -q "RESTORE DATABASE studio FROM Disk('backups', '$name')"; then
    # The other servers need their tables only: replication brings the rows.
    quest sql --server 2 -q "RESTORE DATABASE studio FROM Disk('backups', '$name') SETTINGS structure_only = 1"
    quest sql --server 3 -q "RESTORE DATABASE studio FROM Disk('backups', '$name') SETTINGS structure_only = 1"
    restored="$name"
    break
  fi
done
if [[ -z "$restored" ]]; then
  echo "no backup can be restored"
  exit 1
fi
echo "restored $restored"
quest sql --server 1 -q "SYSTEM SYNC REPLICA studio.game_events"

# Only what is not there yet, and each event once, straight from the file.
quest sql --server 1 -q "
  INSERT INTO studio.game_events
  SELECT * FROM input('event_id String, event_type String, player_id String, server_id String,
    event_time DateTime64(3), platform String, amount UInt32')
  WHERE event_id NOT IN (SELECT event_id FROM studio.game_events) LIMIT 1 BY event_id
  FORMAT JSONEachRow" <"$JOURNAL"

for n in 1 2 3; do
  quest sql --server $n -q "SYSTEM SYNC REPLICA studio.game_events"
  quest sql --server $n -q "SELECT getMacro('replica'), count(), uniqExact(event_id) FROM studio.game_events"
done
