#!/usr/bin/env bash
# Builds the Sirens Echo image without publishing, so a Dockerfile or build
# script fault fails a pull request instead of the merge. See
# docs/sirens-echo-deploy.md.
set -euo pipefail

# No tag anyone can push and no --push. This proves the build, nothing else.
# The publish job remains the only thing that ships an image.
docker build -t sirens-echo:pr-check .
echo "image build succeeded"
