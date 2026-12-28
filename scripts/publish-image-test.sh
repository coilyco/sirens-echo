#!/usr/bin/env bash
# Drives publish-image.sh against a stub docker and git, so the retry rule is
# checked without a daemon or a registry. See docs/sirens-echo-deploy.md.
set -euo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/publish-image-test.XXXXXX")
trap 'rm -rf "${work}"' EXIT
mkdir "${work}/bin"

# The stub docker fails the first build as FIRST_BUILD_OUTPUT says, logs each nonce,
# and answers the tag lookup as MANIFEST says: absent, present or error.
cat >"${work}/bin/docker" <<'STUB'
#!/usr/bin/env bash
case "$1" in
  build)
    n=$(($(cat "${STUB_DIR}/builds" 2>/dev/null || echo 0) + 1))
    echo "$n" >"${STUB_DIR}/builds"
    for arg in "$@"; do
      case "$arg" in SIRENS_ECHO_BUILD_NONCE=*) echo "${arg#*=}" >>"${STUB_DIR}/nonces" ;; esac
    done
    if [ "$n" -eq 1 ] && [ -n "${FIRST_BUILD_OUTPUT:-}" ]; then
      echo "${FIRST_BUILD_OUTPUT}" >&2
      exit 1
    fi
    ;;
  push) echo pushed >>"${STUB_DIR}/pushes" ;;
  manifest)
    case "${MANIFEST:-absent}" in
      absent) if [ -f "${STUB_DIR}/pushes" ]; then
          # LAG: the first read-back after the push misses, as ghcr did on 12-28.
          if [ -n "${LAG:-}" ] && [ ! -f "${STUB_DIR}/lagged" ]; then touch "${STUB_DIR}/lagged"; exit 1; fi
          exit 0
        fi
        echo "no such manifest: ghcr.io/coilyco/sirens-echo:tag" >&2; exit 1 ;;
      error) echo "Get ghcr.io: unauthorized" >&2; exit 1 ;;
    esac
    ;;
  buildx) echo "sha256:feedface" ;;
esac
STUB
cat >"${work}/bin/git" <<'STUB'
#!/usr/bin/env bash
printf 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\trefs/heads/main\n'
STUB
chmod +x "${work}/bin/docker" "${work}/bin/git"

run() {
  rm -f "${work}/builds" "${work}/nonces" "${work}/pushes" "${work}/lagged"
  PATH="${work}/bin:${PATH}" STUB_DIR="${work}" GITHUB_TOKEN=t AGENT_COMPOSE_TOKEN=t \
    GITHUB_SHA=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb GITHUB_RUN_ID=7 FIRST_BUILD_OUTPUT="$1" \
    MANIFEST="${MANIFEST:-absent}" LAG="${LAG:-}" PUBLISH_VERIFY_WAIT=0 \
    bash "${script_dir}/publish-image.sh" >"${work}/out" 2>&1
}

# A lost stage image retries once with a fresh nonce and then publishes.
run 'invalid from flag value compose: No such image: sha256:f13b'
[ "$(cat "${work}/builds")" = 2 ] || { echo "lost stage image: want 2 builds" >&2; exit 1; }
[ "$(sort -u "${work}/nonces" | wc -l | tr -d ' ')" = 2 ] || { echo "retry reused its nonce" >&2; exit 1; }
[ -f "${work}/pushes" ] || { echo "retry never pushed" >&2; exit 1; }

# Any other build failure fails at once, with no second attempt and no push.
if run 'go: build failed'; then echo "a real build fault was swallowed" >&2; exit 1; fi
[ "$(cat "${work}/builds")" = 1 ] || { echo "real fault: want 1 build" >&2; exit 1; }
[ ! -f "${work}/pushes" ] || { echo "a failed build pushed" >&2; exit 1; }

# A tag that already has a manifest is not rebuilt or pushed, and the run says why.
MANIFEST=present run ''
[ ! -f "${work}/builds" ] || { echo "an existing tag was rebuilt" >&2; exit 1; }
[ ! -f "${work}/pushes" ] || { echo "an existing tag was pushed over" >&2; exit 1; }
grep -q 'already published at sha256:feedface' "${work}/out" || { echo "skip did not name the digest" >&2; exit 1; }
grep -q 'catalogue change needs a source commit' "${work}/out" || { echo "skip did not say why" >&2; exit 1; }

# A registry error is not "absent", so nothing is built and the run fails.
if MANIFEST=error run ''; then echo "a registry error was read as an absent tag" >&2; exit 1; fi
[ ! -f "${work}/builds" ] || { echo "a registry error still built" >&2; exit 1; }

# A read-back that misses right after the push is retried, so a published image passes.
LAG=1 run ''
[ -f "${work}/lagged" ] || { echo "the lag case never missed" >&2; exit 1; }
grep -q 'manifest not readable yet (1/5)' "${work}/out" || { echo "the miss was not retried" >&2; exit 1; }
grep -q 'verified immutable manifest' "${work}/out" || { echo "a lagging registry failed a published image" >&2; exit 1; }

echo "publish-image retry and skip rules hold"
