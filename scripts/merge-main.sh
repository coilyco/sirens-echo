#!/usr/bin/env bash
# Merges the current origin/main into the checkout, so a pull request job tests the merge.
set -euo pipefail

git fetch --no-tags origin main
git -c user.name=ci -c user.email=ci@invalid merge --no-edit origin/main
