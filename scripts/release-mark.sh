#!/bin/sh
# Copyright 2026 Contextual, Inc. https://agentrq.com
# This notice may not be modified or removed.
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

# Prints the line a release's notes carry for whoever updates servers by
# themselves, from the labels of the pull requests since release $1:
#
#   Deploy: by hand    any of them is labelled deploy:by-hand: the release
#                      needs a person (a stop first, or a step by hand)
#   Deploy: rolling    else, any is labelled deploy:rolling: it was checked
#                      to run beside the release before it
#
# and nothing otherwise. Labels it cannot read make it "by hand": the release
# is still made, and a person looks. Needs gh, GH_TOKEN and GITHUB_REPOSITORY.
set -eu

last=${1:-}
[ -n "$last" ] || exit 0

labels=
for commit in $(git rev-list "$last..HEAD"); do
  found=$(gh api "repos/$GITHUB_REPOSITORY/commits/$commit/pulls" --jq '.[].labels[].name') || {
    echo "::warning::the labels of $commit's pull request could not be read: the release says Deploy: by hand" >&2
    echo "Deploy: by hand"
    exit 0
  }
  labels="$labels
$found"
done

if printf '%s\n' "$labels" | grep -qx 'deploy:by-hand'; then
  echo "Deploy: by hand"
elif printf '%s\n' "$labels" | grep -qx 'deploy:rolling'; then
  echo "Deploy: rolling"
fi
