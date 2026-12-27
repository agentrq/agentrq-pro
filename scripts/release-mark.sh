#!/bin/sh
# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

# Prints the line a release's notes carry for whoever updates servers by
# themselves, from the labels of the pull requests since release $1:
#
#   Deploy: by hand    any of them is labelled deploy:by-hand: the release
#                      needs a person (a stop first, or a step by hand)
#   Deploy: rolling    else, the release pull request, the one into main that
#                      made the commit released, is labelled deploy:rolling:
#                      these commits were checked to run beside the release
#                      before them. On any other it would clear also what was
#                      merged after it, so it does not count there.
#
# and nothing otherwise. Labels it cannot read make it "by hand": the release
# is still made, and a person looks. Needs gh, GH_TOKEN and GITHUB_REPOSITORY.
set -eu

last=${1:-}
[ -n "$last" ] || exit 0

head=$(git rev-parse HEAD)
# "<base branch> <label>", a line for each.
labels=
released=
for commit in $(git rev-list "$last..HEAD"); do
  # $base is jq's own variable, not the shell's.
  # shellcheck disable=SC2016
  found=$(gh api "repos/$GITHUB_REPOSITORY/commits/$commit/pulls" \
    --jq '.[] | .base.ref as $base | .labels[].name | "\($base) \(.)"') || {
    echo "::warning::the labels of $commit's pull request could not be read: the release says Deploy: by hand" >&2
    echo "Deploy: by hand"
    exit 0
  }
  labels="$labels
$found"
  [ "$commit" != "$head" ] || released=$found
done

if printf '%s\n' "$labels" | grep -qx '[^ ]* deploy:by-hand'; then
  echo "Deploy: by hand"
elif printf '%s\n' "$released" | grep -qx 'main deploy:rolling'; then
  echo "Deploy: rolling"
fi
