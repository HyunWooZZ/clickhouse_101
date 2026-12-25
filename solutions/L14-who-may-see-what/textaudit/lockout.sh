#!/usr/bin/env bash
# The runbook is right. The mistake is in the audit.
set -euo pipefail
login="${SUPPORT_LOGIN_FILE:-.quest/support_app.env}"

# The view that feeds the revenue works with Mira's rights. Give it an owner that
# nobody can log in with. Mira goes at the end: an INSERT that is on its way right
# now still has the old definer.
quest sql -q "
  CREATE USER view_owner NOT IDENTIFIED HOST NONE;
  GRANT SELECT ON game.events TO view_owner;
  GRANT INSERT ON game.revenue TO view_owner;
  ALTER TABLE game.revenue_mv MODIFY SQL SECURITY DEFINER DEFINER = view_owner"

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
