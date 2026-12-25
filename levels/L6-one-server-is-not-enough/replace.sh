#!/usr/bin/env bash
# Runbook: server 1 is gone for good. A new machine has its name, an empty disk,
# and an empty database studio. Give it its table and its rows back, while servers
# 2 and 3 keep taking INSERTs. quest runs this file as soon as the machine is up.
#
# The previous owner's note: "Copy the table's definition from another server.
# Replication does the rest." Nobody ever tried.
set -euo pipefail

# TODO(L6-3): run it by hand first, one command at a time. What does server 1 say?
table=$(quest sql --server 2 --format TSVRaw -q "SHOW CREATE TABLE studio.game_events")
quest sql --server 1 -q "$table"
