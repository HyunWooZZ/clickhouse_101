#!/usr/bin/env bash
# Prints the levels a run of the workflow `levels` plays, as a JSON array, and
# says why on stderr. scripts/ci-levels.sh knows which files affect which levels.
#
#   workflow_dispatch  the levels asked for
#   schedule           every level
#   pull_request       what the pull request changes against its base, and what
#                      its solutions-pr/<branch> changes against `solutions`
#   push to main       nothing, if a pull request brought exactly these files, was
#                      up to date with main, and passed. Otherwise what the push
#                      changed.
#
# Needs the full history (fetch-depth: 0), and from the environment: EVENT,
# INPUT (dispatch), BASE and BRANCH (pull request), BEFORE, SHA, REPO, and
# GH_TOKEN (push).
set -euo pipefail

cd "$(dirname "$0")/.."

# changed prints the levels that the paths between two commits affect, and
# every level if the first is not known (a new branch, a force push).
changed() {
  if ! git cat-file -e "$1^{commit}" 2>/dev/null; then
    echo "no usable base ($1): playing every level" >&2
    scripts/ci-levels.sh --list all
    return
  fi
  git diff --no-renames --name-only "$1" "$2" | scripts/ci-levels.sh --files
}

# played succeeds if the pull request that brought commit $SHA has already
# played the same files.
played() {
  local pr head runs
  pr=$(gh api "repos/$REPO/commits/$SHA/pulls" -q '[.[] | select(.merged_at)][0].number // empty') || return 1
  [[ -n "$pr" ]] || return 1
  head=$(gh api "repos/$REPO/pulls/$pr" -q .head.sha) || return 1
  git fetch -q origin "refs/pull/$pr/head" || return 1
  [[ "$(git rev-parse "$SHA^{tree}")" == "$(git rev-parse "$head^{tree}")" ]] || return 1
  # Otherwise the pull request was tested on an older main.
  git merge-base --is-ancestor "$BEFORE" "$head" || return 1
  runs=$(gh run list -R "$REPO" --workflow levels.yml --commit "$head" --event pull_request \
    --json conclusion -q 'map(select(.conclusion == "success")) | length') || return 1
  [[ "$runs" -gt 0 ]] || return 1
  echo "#$pr passed with exactly these files ($head): nothing to play" >&2
}

case "$EVENT" in
  workflow_dispatch) scripts/ci-levels.sh --list "${INPUT:-all}" ;;
  schedule) scripts/ci-levels.sh --list all ;;
  pull_request)
    echo "playing what this pull request changes" >&2
    levels=$(changed "$BASE" HEAD)
    solutions="origin/solutions-pr/$BRANCH"
    if git rev-parse -q --verify "$solutions" >/dev/null; then
      fork=$(git merge-base origin/solutions "$solutions")
      more=$(git diff --no-renames --name-only "$fork" "$solutions" -- solutions | scripts/ci-levels.sh --files)
      levels=$(jq -nc --argjson a "$levels" --argjson b "$more" '$a + $b | unique')
    fi
    echo "$levels" ;;
  push)
    if played; then
      echo '[]'
    else
      echo "playing what this push changed" >&2
      changed "$BEFORE" "$SHA"
    fi ;;
  *)
    echo "unknown event: $EVENT" >&2
    exit 2 ;;
esac
