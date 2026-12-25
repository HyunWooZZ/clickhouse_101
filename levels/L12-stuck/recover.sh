#!/usr/bin/env bash
# Runbook: studio.purchases on three servers, after a bad night. Before every check
# quest starts empty servers, plays the same night, and runs this file.
#
# The log of the night:
#   - Server 1 crashed with two batches it had not acknowledged. The loader sent both
#     to server 3, and got an OK for both.
#   - Server 2 took one more batch, said OK, and went down. Somebody took it for dead
#     and ran the runbook of L6 on server 3: SYSTEM DROP REPLICA 'server2'. Then
#     server 2 came back, with its disk.
#   - Somebody ran the UPDATE of L12-2 again. Then a player asked to be deleted:
#     DELETE WHERE player_id = 'p0000042'.
# The loader numbers its batches (column batch), and has an OK for each from 1 to 24.
#
# The previous owner's note: "Replicas sort it out among themselves. If they do not,
# restart them."
set -euo pipefail

# TODO(L12-3): ask each server what it is waiting for, and which batches it has.
for n in 1 2 3; do
  quest sql --server "$n" -q "SYSTEM RESTART REPLICAS"
done
