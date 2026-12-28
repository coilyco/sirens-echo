#!/usr/bin/env bash
set -euo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=scripts/lib/catalog-head.sh
. "${script_dir}/lib/catalog-head.sh"

registry="ghcr.io"
image_name="coilyco/sirens-echo"

# The workflow's GITHUB_TOKEN, which needs packages: write on the job.
if [ -z "${GITHUB_TOKEN:-}" ]; then
  echo "GITHUB_TOKEN is required for the trusted image-publish lane." >&2
  exit 1
fi

sha="${GITHUB_SHA:-$(git rev-parse HEAD)}"
case "${sha}" in
  *[!0-9a-f]*|"")
    echo "sirens-echo source sha is not a lowercase hexadecimal commit id." >&2
    exit 1
    ;;
esac
if [ "${#sha}" -ne 40 ]; then
  echo "sirens-echo source sha must be a full 40-character commit id." >&2
  exit 1
fi

image="${registry}/${image_name}:${sha}"
docker_config="$(mktemp -d "${TMPDIR:-/tmp}/publish-docker.XXXXXX")"
trap 'rm -rf "${docker_config}"' EXIT
chmod 700 "${docker_config}"
export DOCKER_CONFIG="${docker_config}"

printf '%s' "${GITHUB_TOKEN}" \
  | docker login "${registry}" --username "${GITHUB_ACTOR:-coilyco-ops}" --password-stdin

# A tag names one image (COI-1815): a rebuild at this sha could bake other bundles.
# Only an absent tag is built, and any other registry answer stops the run.
if existing=$(docker manifest inspect "${image}" 2>&1); then
  digest=$(docker buildx imagetools inspect "${image}" --format '{{.Manifest.Digest}}')
  echo "==> ${image} is already published at ${digest}, so nothing was built." >&2
  echo "A catalogue change needs a source commit, which gets a new tag." >&2
  exit 0
elif ! printf '%s' "${existing}" | grep -qiE 'no such manifest|manifest unknown'; then
  echo "could not tell whether ${image} exists: ${existing}" >&2
  exit 1
fi

catalog_ref="${AOS_CATALOG_REF:-main}"
catalog_sha=$(catalog_head "${catalog_ref}")
: "${AGENT_COMPOSE_TOKEN:?the image fetches the private agent-compose release: set AGENT_COMPOSE_TOKEN, locally from gh auth token}"

echo "==> building ${image} against catalogue ${catalog_ref} at ${catalog_sha}"
# The nonce gives each run its own stage images. See docs/sirens-echo-deploy.md.
# The source label links the package to this repo, so GITHUB_TOKEN can push it.
build_log="$(mktemp "${TMPDIR:-/tmp}/publish-build.XXXXXX")"
trap 'rm -rf "${docker_config}" "${build_log}"' EXIT
build_image() {
  local nonce
  nonce="${GITHUB_RUN_ID:-local}-$(date +%s)-$$-${1}"
  docker build \
    --pull \
    --secret id=agent_compose_token,env=AGENT_COMPOSE_TOKEN \
    --label org.opencontainers.image.source=https://github.com/coilyco/sirens-echo \
    --build-arg SIRENS_ECHO_REVISION="${sha}" \
    --build-arg SIRENS_ECHO_BUILD_NONCE="${nonce}" \
    --build-arg AOS_CATALOG_REF="${catalog_ref}" \
    --build-arg AOS_CATALOG_HEAD="${catalog_sha}" \
    -t "${image}" \
    . 2>&1 | tee "${build_log}"
}
# One retry, and only for the daemon losing a stage image mid-build. Any other
# failure is a real build fault and must fail the first time.
if ! build_image 1; then
  if grep -q 'No such image: sha256:' "${build_log}"; then
    echo "==> the daemon lost a stage image mid-build, retrying once with fresh stage ids" >&2
    build_image 2
  else
    exit 1
  fi
fi

echo "==> publishing ${image}"
docker push "${image}"

# ghcr answered "manifest unknown" 1.5 s after a finished push (12-28, 55c68e44), so the
# read-back waits for the registry instead of failing a published image.
attempts=${PUBLISH_VERIFY_ATTEMPTS:-5}
for attempt in $(seq 1 "${attempts}"); do
  if docker manifest inspect "${image}" >/dev/null; then
    echo "verified immutable manifest ${image}"
    exit 0
  fi
  echo "==> manifest not readable yet (${attempt}/${attempts})" >&2
  sleep "${PUBLISH_VERIFY_WAIT:-3}"
done
echo "published ${image} but the manifest never became readable" >&2
exit 1
