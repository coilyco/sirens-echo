#!/usr/bin/env bash
# The tracked agentic-os pin a pull request's role-check composes against.

# catalog_pin_read prints the commit the pin file names: its one non-comment line, which
# must be 40 hex characters.
catalog_pin_read() {
  local file="${1:?catalog_pin_read needs the pin file}" sha
  [ -f "${file}" ] || { echo "catalog-pin: ${file} does not exist" >&2; return 1; }
  sha=$(grep -v '^[[:space:]]*#' "${file}" | grep -v '^[[:space:]]*$' || true)
  if [ "$(printf '%s\n' "${sha}" | wc -l)" -ne 1 ] || ! printf '%s' "${sha}" | grep -Eq '^[0-9a-f]{40}$'; then
    echo "catalog-pin: ${file} must hold exactly one 40-hex commit, got: ${sha:-nothing}" >&2
    return 1
  fi
  printf '%s' "${sha}"
}

# catalog_fetch_at clones one commit of the catalogue into dir.
catalog_fetch_at() {
  local dir="${1:?dir}" sha="${2:?sha}" url="${3:-https://github.com/coilyco/agentic-os.git}"
  git init -q "${dir}"
  git -C "${dir}" remote add origin "${url}"
  git -C "${dir}" fetch -q --depth 1 origin "${sha}"
  git -C "${dir}" checkout -q --detach FETCH_HEAD
}
