#!/usr/bin/env bash
# Local `just image` build. The bundles are committed under agent/bundles, so the
# image takes them from this checkout and fetches nothing.
set -euo pipefail

docker build -t sirens-echo:dev "$@" .
