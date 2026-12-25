#!/usr/bin/env bash
# Runbook: restart the three servers of the cluster studio, so that each works
# with the new setting. It already waits in config.d/fetch-limit.xml on every
# server. The loader and the dashboard go on while quest runs this file.
#
# The previous owner's note: "One after the other, so two of three are always up."
set -euo pipefail

for n in 1 2 3; do
  quest down --server "$n"
  # TODO(L8-2): this returns as soon as the server answers SELECT 1. What does it
  # not have yet at that moment, and who needs it when the next one goes down?
  quest up --server "$n"
done
