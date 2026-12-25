#!/usr/bin/env bash
# Runbook for a bad Monday. quest runs this file while everybody else works.
#
# 1. Mira, an engineer, left on Friday. Nothing of Mira may get in any more.
# 2. The password of the account support_app is on a public web page, and a
#    stranger uses it.
#
# Two processes of our support tool use support_app, too. Each of them reads its
# login from the file below again, at least every 5 seconds. Nobody who still works
# here may be refused, and no INSERT either.
#
# The previous owner's note: "Somebody leaves: take their role away. A password
# leaks: change it. Two commands, done."
set -euo pipefail

login="${SUPPORT_LOGIN_FILE:-.quest/support_app.env}"

# TODO(L14-3): after a check, the accounts stay as this file left them. Go through
# it one command at a time. Who can still get in, and who can no longer work?
quest sql -q "REVOKE engineer FROM mira"

new="$(openssl rand -hex 16)"
quest sql -q "ALTER USER support_app IDENTIFIED BY '$new'"
printf 'SUPPORT_USER=support_app\nSUPPORT_PASSWORD=%s\n' "$new" >"$login"
