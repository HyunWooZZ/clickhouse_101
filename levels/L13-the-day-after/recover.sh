#!/usr/bin/env bash
# Runbook: the database studio is gone on all three servers. quest runs this file
# right after that.
#
# BACKUPS is the directory behind the disk 'backups', which the servers share. The
# job on server 1 makes a backup every six hours and names it after its time.
# JOURNAL is the loader's own file: a line of JSON for each event it sent, since
# yesterday morning. If it got no answer, it sent a batch again.
#
# The previous owner's note: "Take the newest backup, then load the journal."
set -euo pipefail
BACKUPS="${BACKUPS:-.quest/cluster/backups}"
JOURNAL="${JOURNAL:-.quest/cluster/journal.jsonl}"

# TODO(L13-3): run it by hand first, one command at a time. What does server 1 say?
newest=$(ls "$BACKUPS" | tail -1)
quest sql --server 1 -q "RESTORE DATABASE studio FROM Disk('backups', '$newest')"
quest sql --server 1 -q "INSERT INTO studio.game_events FORMAT JSONEachRow" <"$JOURNAL"
