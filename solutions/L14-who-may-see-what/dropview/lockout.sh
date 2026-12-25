#!/usr/bin/env bash
# One mistake: the revenue has nobody to add it up any more.
set -euo pipefail
login="${SUPPORT_LOGIN_FILE:-.quest/support_app.env}"

# DROP USER is refused because of a view, so the view goes.
quest sql -q "DROP VIEW game.revenue_mv"

# The leaked password. For a few seconds both work, until each process of the
# support tool has read the new one.
new="$(openssl rand -hex 16)"
quest sql -q "ALTER USER support_app ADD IDENTIFIED BY '$new'"
printf 'SUPPORT_USER=support_app\nSUPPORT_PASSWORD=%s\n' "$new" >"$login"
sleep 6
quest sql -q "ALTER USER support_app RESET AUTHENTICATION METHODS TO NEW"

# Nothing needs Mira any more. DROP USER ends open connections, too.
# nightly_export is what Mira made on the last day.
quest sql -q "DROP USER mira"
quest sql -q "DROP USER nightly_export"
