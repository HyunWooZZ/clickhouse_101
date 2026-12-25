#!/usr/bin/env bash
set -euo pipefail
quest sql -q "ALTER TABLE studio.purchases UPDATE amount = toUInt32(replaceAll(trimBoth(price), ',', '')) WHERE 1"
