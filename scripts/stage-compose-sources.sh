#!/usr/bin/env bash
# Bake one verified bundle per roster role. roles.kdl is purely additive: it
# grants a role its allowlisted skills, it does not decide which roles exist.
# sirens-echo-compose expands the graph and writes the declaration agent-compose
# consumes. See docs/sirens-echo-compose.md.
set -euo pipefail

# Usage: stage-compose-sources.sh <bundle out dir> <catalogue> [catalogue...]
# A wider layer passes several catalogues; the image build passes one.
bundles=${1:?usage: stage-compose-sources.sh <bundle out dir> <catalogue>...}
shift
[ $# -gt 0 ] || { echo "stage-compose-sources: name at least one catalogue" >&2; exit 1; }
catalog_flags=()
for catalog in "$@"; do
    catalog_flags+=(--catalog "$catalog")
done
compose_dir=${SIRENS_ECHO_COMPOSE_DIR:-agent/compose}

mkdir -p "$bundles"
# Composition runs from the declaration's directory, so this must be absolute.
bundles=$(cd "$bundles" && pwd)

# A scratch HOME with a minimal config keeps this hermetic. Without the config
# the run converges a whole home tree instead of materializing a bundle.
scratch_home=$(mktemp -d)
trap 'rm -rf "$scratch_home" "$compose_dir/skills" "$compose_dir"/aos-public.kdl "$compose_dir"/request.*.kdl' EXIT
mkdir -p "$scratch_home/.agent-compose" "$scratch_home/.claude"
cat > "$scratch_home/.agent-compose/agent-compose.yaml" <<YAML
load_points:
  claude: $scratch_home/.claude/CLAUDE.md
YAML

# The image build hands in a binary already compiled by the build stage, so
# that stage needs no Go toolchain work of its own.
generator=${SIRENS_ECHO_COMPOSE_BIN:-}
if [ -z "$generator" ]; then
    generator=$scratch_home/sirens-echo-compose
    go build -o "$generator" ./cmd/sirens-echo-compose
fi

# The roster is the authority on which roles exist, not roles.kdl. That file is
# purely additive: it grants skills to a role, it does not create one.
HOME=$scratch_home agent-compose roster >/dev/null
person=$scratch_home/.agent-compose/sources/personality/person.json
if [ ! -f "$person" ]; then
    echo "stage-compose-sources: agent-compose roster wrote no person.json" >&2
    exit 1
fi
# The roster describes retired roles too, and compose refuses one by name rather
# than skipping it, so they are dropped here. teable:coilyco-gaming/sirens-echo#7720.
bakeable_roles() {
    python3 -c '
import json, sys
d = json.load(open(sys.argv[1]))
roles = d["roles"]
order = d.get("role_order") or sorted(roles)
# Absent on a live role rather than false.
print("\n".join(r for r in order if not (roles.get(r) or {}).get("archived")))
' "$1"
}

roles=$(bakeable_roles "$person")
if [ -z "$roles" ]; then
    echo "stage-compose-sources: the roster declares no role" >&2
    exit 1
fi
echo "stage-compose-sources: baking $(echo "$roles" | wc -w | tr -d ' ') roster roles"

# Community person-package roles bake beside the core roster ones, each from a
# request gaining a person-source node. See docs/sirens-echo-compose.md.
person_dir=${SIRENS_ECHO_PERSON_DIR:-agent/compose/person}
community_roles=""
person_rel=""
if [ -d "$person_dir" ]; then
    person_out=$(mktemp -d "$scratch_home/person.XXXXXX")
    HOME=$scratch_home agent-compose roster --person-source "$person_dir" --out "$person_out" >/dev/null
    community_roles=$(bakeable_roles "$person_out/person.json")
    if [ -z "$community_roles" ]; then
        echo "stage-compose-sources: $person_dir declares no role" >&2
        exit 1
    fi
    # A slug owned by both rosters would silently overwrite a core bundle.
    for role in $community_roles; do
        if echo "$roles" | grep -qx "$role"; then
            echo "stage-compose-sources: role $role exists in both rosters" >&2
            exit 1
        fi
    done
    person_rel=$(python3 -c 'import os,sys; print(os.path.relpath(os.path.abspath(sys.argv[1]), os.path.abspath(sys.argv[2])))' "$person_dir" "$compose_dir")
    echo "stage-compose-sources: baking $(echo "$community_roles" | wc -w | tr -d ' ') community roles from $person_dir"
fi

# Per-role seat names, because one request template bakes every roster role and
# an identity in it would rename all of them. See docs/sirens-echo-identity.md.
seat_identity() {
    case "$1" in
        sysadmin) printf '    identity name="Echo"\n' ;;
        *) printf '' ;;
    esac
}

# An agent alone in a guild has no seat to defer to. The lane this was added for
# is retired, so removing it is open rather than settled. agent-compose#304.
seat_boundary_omissions() {
    case "$1" in
        platform) printf '    boundary-omit "suggest-external-comms"\n' ;;
        # Echo's 15 KB of routing doctrine for seats it does not have. COI-2656.
        prod-manager) printf '    boundary-omit "build-foundational-software" "modify-live-backend" "seek-external-validation" "suggest-external-comms"\n' ;;
        *) printf '' ;;
    esac
}

# Echo carries its own voice and run guidance, so the card drops both. Needs agent-compose
# 2.208.0 or later, the first release that knows the node. COI-2656.
seat_card_omissions() {
    case "$1" in
        prod-manager) printf '    card-omit "voice" "run"\n' ;;
        *) printf '' ;;
    esac
}

# person carries a request person-source node for community-package roles, so
# agent-compose selects the package instead of the embedded Core Roster.
bake_role() {
    role=$1
    person=${2:-}
    "$generator" "${catalog_flags[@]}" --role "$role" --compose-dir "$compose_dir"
    out=$bundles/$role
    rm -rf "$out"
    mkdir -p "$out"
    identity=$(seat_identity "$role")
    omissions=$(seat_boundary_omissions "$role")
    card_omissions=$(seat_card_omissions "$role")
    awk -v role="$role" -v identity="$identity" -v omissions="$omissions" -v card_omissions="$card_omissions" -v person="$person" '
        /^    role "/ {
            print "    role \"" role "\""
            if (identity != "") { print identity }
            if (omissions != "") { print omissions }
            if (card_omissions != "") { print card_omissions }
            if (person != "") { print person }
            next
        }
        { print }
    ' "$compose_dir/request.kdl" > "$compose_dir/request.$role.kdl"
    ( cd "$compose_dir" && HOME=$scratch_home agent-compose compose "request.$role.kdl" --out "$out" >/dev/null )
    # The materializer names the tree by content hash; flatten it so the role
    # slug alone selects a bundle at runtime.
    tree=$(find "$out" -mindepth 1 -maxdepth 1 -type d | head -1)
    mv "$tree"/* "$out"/ && rmdir "$tree"
    HOME=$scratch_home agent-compose verify "$out"
}

# An entry for a role the roster lost grants its skills to nothing, and is
# indistinguishable from a role deliberately left bare. sirens-echo#1147.
"$generator" --compose-dir "$compose_dir" \
    --check-roster "$(echo "$roles" "$community_roles" | tr -s ' \n' ',' | sed 's/,$//')"

for role in $roles; do
    bake_role "$role"
done
for role in $community_roles; do
    bake_role "$role" "    person-source \"$person_rel\""
done

# A vendored core personality is a checked mirror, not a fork: each body must
# match what the embedded roster bakes. See agent/compose/person/README.md.
for vendored in "$person_dir"/definitions/skills/personality-*/SKILL.md; do
    [ -e "$vendored" ] || continue
    slug=$(basename "$(dirname "$vendored")")
    baked=$(find "$bundles" -path "*/content/skills/roster%3Acore/$slug/SKILL.md" | head -1)
    if [ -z "$baked" ]; then
        echo "stage-compose-sources: $slug has no core counterpart in this bake, drift unchecked"
        continue
    fi
    if ! cmp -s "$vendored" "$baked"; then
        echo "stage-compose-sources: $vendored drifted from the embedded core body ($baked)" >&2
        exit 1
    fi
done
