#!/usr/bin/env bash
# Puts the reference solutions into solutions/, which main ignores.
#
#   scripts/fetch-solutions.sh [branch]
#
# The branch `solutions` matches main. A pull request that changes a level and
# its solutions pushes them to solutions-pr/<its branch>, so that other pull
# requests keep testing against main's. When it is merged, the workflow
# solutions-pr moves them to `solutions`.
set -euo pipefail

cd "$(dirname "$0")/.."
ref=solutions
if [[ -n "${1:-}" ]] && git ls-remote --exit-code --heads origin "solutions-pr/$1" >/dev/null; then
  ref="solutions-pr/$1"
fi
echo "Using the reference solutions from $ref"
git fetch --depth=1 origin "$ref"
git restore --source=FETCH_HEAD --worktree -- solutions
