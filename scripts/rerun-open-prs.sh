#!/usr/bin/env bash
# After a push to main, re-runs the latest finished ci run of every open pull request, so
# the merge-main action merges the main that just landed. A run still queued or running
# takes main when its own checkout starts. COI-708
set -euo pipefail

repo="${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is not set}"

while read -r sha; do
  [ -n "${sha}" ] || continue
  row=$(gh run list --repo "${repo}" --workflow ci.yml --commit "${sha}" --event pull_request \
    --limit 1 --json databaseId,status --jq '.[] | "\(.databaseId) \(.status)"')
  [ -n "${row}" ] || { echo "no ci run for ${sha}, skipped"; continue; }
  id=${row% *}
  status=${row#* }
  if [ "${status}" != completed ]; then
    echo "run ${id} is ${status}, skipped"
    continue
  fi
  gh run rerun "${id}" --repo "${repo}"
  echo "re-ran ${id} for ${sha}"
done < <(gh pr list --repo "${repo}" --state open --limit 100 --json headRefOid --jq '.[].headRefOid')
