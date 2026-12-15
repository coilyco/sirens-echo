# Per-repo task manifest. Run `just` (or `just --list`) to see every verb.
#
# Recipes take trailing arguments directly: `just test ./internal/...`.
#
# Multi-step verbs route through scripts/task.sh, which also installs the
# commit hook on the way past and stamps SIRENS_ECHO_RUNNER so a dataset can
# name the checkout that produced it. Verbs naming their tool directly here do
# neither, which is the same split the previous manifest had.

set positional-arguments

# Default target: list every available recipe.
default:
    @just --list --unsorted

# Install the pre-commit hooks into this checkout. Run on a fresh clone or after .pre-commit-config.yaml changes.
setup *ARGS:
    @bash scripts/task.sh setup "$@"

# Run every check a push must pass, in order, with pre-commit last.
gate *ARGS:
    @bash scripts/task.sh gate "$@"

# Compile Sirens Echo.
build *ARGS:
    @bash scripts/task.sh build "$@"

# Load every tracked definition and verify its selected response policy.
policy-check *ARGS:
    @bash scripts/task.sh policy-check "$@"

# Drive the coalescing lane with a synthetic feed. No proxy and no token needed.
smoke *ARGS:
    @go run ./cmd/sirens-echo-bridge -smoke 60s "$@"

# Rebuild the Sirens SEED asset pack from its vector source. Stages: logo, banner, discord, emoji, animation, stickers, guide.
seed-assets *ARGS:
    @cd assets/seed/src && uv run --no-project --with skia-pathops==0.9.2 --with fonttools==4.69.1 --with pillow==12.3.0 python build.py "$@"

# Load a checkout of the eco-ops law catalog into the content store. Dry unless -write.
law-seed *ARGS:
    @go run ./cmd/sirens-echo-law-seed "$@"

# Run the SEED forum sync once. Dry unless -write. See docs/sirens-echo-seed.md.
seed-sync *ARGS:
    @go run ./cmd/sirens-echo-seed "$@"

# Build the production container image locally.
image *ARGS:
    @bash scripts/build-image-local.sh "$@"

# Parse the trusted GHCR publisher shell contract and run its retry test.
image-publish-check *ARGS:
    @bash -n scripts/publish-image.sh "$@"
    @bash scripts/publish-image-test.sh

# Stage the reviewed composed sources and materialize one bundle per role.
compose-bundles *ARGS:
    @bash scripts/task.sh compose-bundles "$@"

# Rewrite the tracked rendered-prompt snapshots for every definition.
prompt-dump *ARGS:
    @go run ./cmd/sirens-echo-prompt "$@"

# Fail when a rendered-prompt snapshot no longer matches its sources.
prompt-check *ARGS:
    @go run ./cmd/sirens-echo-prompt --check "$@"

# Rewrite the tracked reference of every number a deployment may set.
knobs *ARGS:
    @go run ./cmd/sirens-echo-knobs "$@"

# Fail when the tracked knob reference no longer matches the table.
knobs-check *ARGS:
    @go run ./cmd/sirens-echo-knobs --check "$@"

# Rewrite the tracked reference of every feature a deployment may turn on or off.
flags *ARGS:
    @go run ./cmd/sirens-echo-flags "$@"

# Fail when the tracked feature reference no longer matches the table.
flags-check *ARGS:
    @go run ./cmd/sirens-echo-flags --check "$@"

# Regenerate the agent's own-authority skill from the deployed guardfile.
guardfile-skill *ARGS:
    @go run ./cmd/sirens-echo-guardfile --guardfile ../../coilyco-bridge/deploy/services/sirens-echo/forgejo-mcp.mcp.kdl "$@"

# Fail when the own-authority skill is stale against the deployed guardfile.
guardfile-skill-check *ARGS:
    @go run ./cmd/sirens-echo-guardfile --check --guardfile ../../coilyco-bridge/deploy/services/sirens-echo/forgejo-mcp.mcp.kdl "$@"

# Load already-baked bundles and fail on one that did not compose.
role-load *ARGS:
    @go run ./cmd/sirens-echo-prompt --bundles agent/bundles "$@"

# Bake the bundles and check every role composes, in one step. What CI runs.
role-check *ARGS:
    @bash scripts/task.sh role-check "$@"

# go vet across the tree. Routed through the script so a hookless checkout installs the commit gate on the way past.
vet *ARGS:
    @bash scripts/task.sh vet "$@"

# Run the unit test suite. Routed through the script so a hookless checkout installs the commit gate on the way past.
test *ARGS:
    @bash scripts/task.sh test "$@"

# Verify every test that skips is on the reviewed skip allowlist.
test-skips *ARGS:
    @bash scripts/task.sh test-skips "$@"

# go mod tidy. Routed through the script so a hookless checkout installs the commit gate on the way past.
tidy *ARGS:
    @bash scripts/task.sh tidy "$@"

# Format Go source.
format *ARGS:
    @bash scripts/task.sh format "$@"

# Run Sirens Echo. Requires Discord, channel, model, and MCP env.
run-echo *ARGS:
    @bash scripts/task.sh run-echo "$@"

# Run the complete repository pre-commit suite.
pre-commit-all *ARGS:
    @pre-commit run --all-files "$@"
