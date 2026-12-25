#!/usr/bin/env bash
set -euo pipefail
# From the newest to the oldest, until one can be restored. A RESTORE that fails
# leaves nothing behind.
restored=""
for name in $(ls -r "$BACKUPS"); do
  if quest sql --server 1 -q "RESTORE DATABASE studio FROM Disk('backups', '$name')"; then
    # The other servers need their tables, too.
    quest sql --server 2 -q "RESTORE DATABASE studio FROM Disk('backups', '$name') SETTINGS allow_non_empty_tables = 1"
    quest sql --server 3 -q "RESTORE DATABASE studio FROM Disk('backups', '$name') SETTINGS allow_non_empty_tables = 1"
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

# A table of its own for the journal, so that SQL can compare the two.
quest sql --server 1 -q "CREATE OR REPLACE TABLE default.journal AS studio.game_events ENGINE = MergeTree ORDER BY event_id"
quest sql --server 1 -q "INSERT INTO default.journal FORMAT JSONEachRow" <"$JOURNAL"

# Only what is not there yet, and each event once: the journal begins before the
# backup, some events came late, and some batches were sent twice.
quest sql --server 1 -q "
  INSERT INTO studio.game_events
  SELECT DISTINCT * FROM default.journal
  WHERE event_id NOT IN (SELECT event_id FROM studio.game_events)"
quest sql --server 1 -q "DROP TABLE default.journal SYNC"

for n in 1 2 3; do
  quest sql --server $n -q "SYSTEM SYNC REPLICA studio.game_events"
  quest sql --server $n -q "SELECT getMacro('replica'), count(), uniqExact(event_id) FROM studio.game_events"
done
