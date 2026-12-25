#!/usr/bin/env bash
# A fixed pause: long enough on a good day.
set -euo pipefail
for n in 1 2 3; do
  quest down --server "$n"
  quest up --server "$n"
  sleep 3
done
