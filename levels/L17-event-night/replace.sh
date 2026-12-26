#!/usr/bin/env bash
# Runbook: server 1 died with its disk, and a new, empty machine has its place.
# It has our config files, and an empty database studio. quest runs this file
# when it is up. It has a minute.
#
# The wall asks every server that lets it in, from that moment on.
#
# The previous owner's note: "Accounts first, so that everybody can go on with
# their work. Then the tables."
set -euo pipefail
cd levels/L17-event-night

# TODO(L17-3): what does the new server know when the wall can log in? And what
# does Keeper still know about the old one?
quest sql --server 1 --queries-file people.sql
quest sql --server 1 --database studio --queries-file schema.sql
