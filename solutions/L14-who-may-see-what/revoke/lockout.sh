#!/usr/bin/env bash
# One mistake: takes the rights away that the view works with.
set -euo pipefail
login="${SUPPORT_LOGIN_FILE:-.quest/support_app.env}"

# Mira may do nothing any more, and cannot log in.
quest sql -q "REVOKE engineer FROM mira; ALTER USER mira HOST NONE"

# The leaked password. For a few seconds both work, until each process of the
# support tool has read the new one.
new="$(openssl rand -hex 16)"
quest sql -q "ALTER USER support_app ADD IDENTIFIED BY '$new'"
printf 'SUPPORT_USER=support_app\nSUPPORT_PASSWORD=%s\n' "$new" >"$login"
sleep 6
quest sql -q "ALTER USER support_app RESET AUTHENTICATION METHODS TO NEW"

# nightly_export is what Mira made on the last day.
quest sql -q "DROP USER nightly_export"
