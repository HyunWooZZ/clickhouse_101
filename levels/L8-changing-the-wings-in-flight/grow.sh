#!/usr/bin/env bash
# Runbook: spread the events of two shards over three. quest runs this file while
# the loader sends batches and the dashboard counts, both through
# studio.game_events on servers 1 and 2.
#
# What there is:
#   - studio.game_events_local on servers 1 and 2, with 3 million rows of November
#     and whatever arrives now. Server 3 has only an empty database studio.
#   - studio.game_events on servers 1 and 2, distributed over the cluster two.
#   - The cluster three, which is all three servers. Nothing uses it yet.
#   - The loader's two buttons, below.
#   - A limit: each of your queries may read 100,000 rows a second, so that
#     copying does not disturb the game. The loader and the dashboard have none.
#
# The previous owner's note: "Point the table at the new cluster. The key spreads
# the rows."
set -euo pipefail

# pause returns when every batch that was sent has its OK, and no new one goes
# out until resume.
pause() { curl -fsS "$LOADER/pause"; }
resume() { curl -fsS "$LOADER/resume"; }

table=$(quest sql --server 1 --format TSVRaw -q "SHOW CREATE TABLE studio.game_events_local")
quest sql --server 3 -q "$table"

# TODO(L8-3): which rows does the new key spread, and which stay where they are?
# And a batch that was sent just before this, and is sent again just after?
for n in 1 2 3; do
  quest sql --server "$n" -q "
    CREATE OR REPLACE TABLE studio.game_events AS studio.game_events_local
    ENGINE = Distributed(three, studio, game_events_local, cityHash64(player_id))"
done
