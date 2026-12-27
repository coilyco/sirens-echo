#!/usr/bin/env bash
# Drives rerun-open-prs.sh against a stub gh: a finished run is re-run, and a running one
# and a pull request with no run are skipped. COI-708
set -euo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/rerun-open-prs-test.XXXXXX")
trap 'rm -rf "${work}"' EXIT
mkdir "${work}/bin"

cat >"${work}/bin/gh" <<'STUB'
#!/usr/bin/env bash
case "$1 $2" in
  "pr list") printf '%s\n' sha-done sha-running sha-none ;;
  "run list")
    case "$*" in
      *sha-done*) echo "101 completed" ;;
      *sha-running*) echo "102 in_progress" ;;
    esac
    ;;
  "run rerun") echo "$3" >>"${STUB_DIR}/reruns" ;;
esac
STUB
chmod +x "${work}/bin/gh"

STUB_DIR="${work}" PATH="${work}/bin:${PATH}" GITHUB_REPOSITORY=o/r bash "${script_dir}/rerun-open-prs.sh" >"${work}/out"
[ "$(cat "${work}/reruns")" = "101" ] || { echo "FAIL: expected only run 101 re-run, got: $(cat "${work}/reruns" 2>/dev/null)" >&2; exit 1; }
grep -q "102 is in_progress" "${work}/out" || { echo "FAIL: the running run was not reported skipped" >&2; exit 1; }
grep -q "no ci run for sha-none" "${work}/out" || { echo "FAIL: the pull request with no run was not reported skipped" >&2; exit 1; }
echo "rerun-open-prs: ok"
