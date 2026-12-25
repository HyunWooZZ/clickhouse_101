#!/usr/bin/env bash
# Another right way: a new account for the support tool instead of a new password.
# It takes one step more, and also ends every connection that was opened with the
# leaked one.
set -euo pipefail
login="${SUPPORT_LOGIN_FILE:-.quest/support_app.env}"

quest sql -q "
  ALTER TABLE game.revenue_mv MODIFY SQL SECURITY DEFINER DEFINER = CURRENT_USER;
  DROP USER mira, nightly_export"

new="$(openssl rand -hex 16)"
quest sql -q "CREATE USER support_app_2 IDENTIFIED BY '$new'; GRANT support TO support_app_2"
printf 'SUPPORT_USER=support_app_2\nSUPPORT_PASSWORD=%s\n' "$new" >"$login"
sleep 7
quest sql -q "DROP USER support_app"
