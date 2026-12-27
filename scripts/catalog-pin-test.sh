#!/usr/bin/env bash
# The pin reader accepts one 40-hex commit and refuses anything else, and the fetch lands
# exactly the commit named, from a local repository so no network is needed. COI-633
set -euo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=scripts/lib/catalog-pin.sh
. "${script_dir}/lib/catalog-pin.sh"
work=$(mktemp -d "${TMPDIR:-/tmp}/catalog-pin-test.XXXXXX")
trap 'rm -rf "${work}"' EXIT

good=$(printf 'a%.0s' $(seq 40))
refuses() {
  local label=$1; shift
  printf '%b' "$*" >"${work}/pin"
  if catalog_pin_read "${work}/pin" >/dev/null 2>&1; then
    echo "FAIL: accepted ${label}" >&2
    exit 1
  fi
}

printf '# why\n%s\n' "${good}" >"${work}/pin"
[ "$(catalog_pin_read "${work}/pin")" = "${good}" ] || { echo "FAIL: read a good pin" >&2; exit 1; }
refuses "a branch name" "main\n"
refuses "a short sha" "abc1234\n"
refuses "two commits" "${good}\n${good}\n"
refuses "an empty file" "# only a comment\n"
if catalog_pin_read "${work}/absent" >/dev/null 2>&1; then echo "FAIL: accepted a missing file" >&2; exit 1; fi

# The fetch lands the pinned commit even once the branch has moved on.
git init -q "${work}/origin"
git -C "${work}/origin" -c user.email=t@t -c user.name=t commit -q --allow-empty -m first
pinned=$(git -C "${work}/origin" rev-parse HEAD)
git -C "${work}/origin" -c user.email=t@t -c user.name=t commit -q --allow-empty -m second
git -C "${work}/origin" config uploadpack.allowAnySHA1InWant true
catalog_fetch_at "${work}/clone" "${pinned}" "file://${work}/origin"
[ "$(git -C "${work}/clone" rev-parse HEAD)" = "${pinned}" ] || { echo "FAIL: fetched the wrong commit" >&2; exit 1; }
echo "catalog pin: ok"
