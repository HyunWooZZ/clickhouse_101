#!/usr/bin/env bash
# Runbook: two changes to studio.purchases never finish. Before every check quest
# makes the table anew, breaks it in the same way, and runs this file.
#
# What happened, in this order:
#   1. The loader stores prices as text. Somebody added the column amount, and ran
#        ALTER TABLE studio.purchases UPDATE amount = toUInt32(price) WHERE 1
#   2. A player asked to be deleted, and we ran
#        ALTER TABLE studio.purchases DELETE WHERE player_id = 'p0000042'
# ClickHouse said OK to both. When this file is through, both have to be done.
#
# The previous owner's note: "Mutations hang now and then. OPTIMIZE gives them a push."
set -euo pipefail

# TODO(L12-2a): which of the two is in the way, and which one do we still need?
quest sql -q "OPTIMIZE TABLE studio.purchases FINAL"

# TODO(L12-2b): prices are whole cents, and 1,250 means 1250. Which other prices are
# no numbers for toUInt32? Ask the table before you change it.
