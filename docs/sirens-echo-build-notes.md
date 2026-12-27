# Build and compose file notes

Why each of these files is shaped the way it is. Each keeps a two-line header that points
here.

## `.github/workflows/ci.yml`

THE JOB STORE SERVICE. `jobstore` is a scratch Postgres thrown away with the job, never the
deployed store: the test creates its table and drops it. Without it the Postgres store's SQL
has no coverage anywhere, which is the silent-success shape docs/sirens-echo-testing.md
exists to catch.

Its DSN is scoped to the `job store SQL` step rather than the job, so the suite above it
still skips those tests and scripts/test-skips.allow stays true locally and in CI alike.

That step runs through ci-job-store-sql.sh rather than a bare `go test`, because go test
prints ok for a skip: a service that never came up would otherwise leave the one step whose
job is to run that SQL green having run none of it.

THE ROLE COMPOSE CHECK runs here as well as at Dockerfile step 26. The image build is what
stops a bad image. This step is what says so in seconds rather than two thirds of the way
through a build.

This repository is public, so every job runs on a GitHub-hosted runner (COI-3096), and CI runs `just pre-commit-all`.

## `agent/compose/person/roles/01-librarian.yaml`

The community librarian, authored here rather than in the Core Roster because the seat
serves the community lanes alone. Single-role package, so no boundary or adjacency entities:
their owners and targets are not defined roles here, and the charter body carries the
hand-offs instead.

## `agent/compose/request.kdl`

The composed identity: Echo runs `manager`. The role named
below is the template's only, rewritten per role by scripts/stage-compose-sources.sh, and
`SIRENS_ECHO_ROLE` picks which baked bundle a deployment loads. This file is composed once
per role at build time.

It carries no `identity` node for the same reason: one template bakes every roster role, so
a seat name here would rename all of them. The stage script injects one per role, and only
ops has one, because only Echo brings its own identity. See docs/sirens-echo-identity.md.

Every source uses `declaration=`, never `root=`. With `root=` the source repository's own
.agents/roles.kdl decides, and agentic-os-kai's roles deliberately bind Kai's career,
job-search, and LinkedIn context because they serve Kai rather than a public Discord agent.
That binding is also what makes `ops` safe here: agentic-os-kai binds infrastructure,
deploy, and hardware to that role, and a declaration admits none of it, so Echo composes the
operator charter without the estate.

## `agent/compose/roles.kdl`

The allowlist, in agent-compose's own role-graph format. Globs are fine here:
scripts/stage-compose-sources.sh expands them against the pinned catalogue and fails on any
match in the denied set, so a pattern cannot quietly reach private context.

This file is purely additive. It grants a role its allowlisted skills and does not decide
which roles exist: the agent-compose roster does, and the build bakes a bundle for every
role in it. A role with no entry here composes the roster identity alone, which is a valid,
deliberately bare agent, and a role added to agent-compose later needs no change here.

It declares no ordinary-skill provider repositories. Sources reach a bundle through the
request's declaration entries, which is the reviewed path, and a globalized provider would
bypass that review.

Patterns expand only against the composed catalogues the build passes, and both the
Dockerfile and `just role-check` pass public agentic-os alone. An agentic-os-kai skill named
here cannot resolve, and an unmatched pattern is a hard error rather than an empty
selection.

## The catalogue pin

A pull request's `just role-check` composes against the agentic-os commit in `agent/catalog.pin`, so an
upstream merge cannot turn it red with no commit here. Push to main and the nightly `role-drift` workflow
run it against agentic-os main, which fails when a catalogue change breaks a role. The image build still
takes main. After fixing the roles, run `just catalog-pin` and commit the new pin (COI-633).

## CI tests the merge with current main

A pull request's jobs check out its head and merge `origin/main` (`.github/actions/merge-main`), so each
run tests the merge as main stands when the run starts. After every push to main, `rerun-open-prs` re-runs
each open pull request's finished `ci` run, which merges the main that just landed. A run still queued
takes main when its own checkout starts. `ci` takes about 2 minutes (median 119s, max 508s over 31
successful runs on 2026-12-27), so a rerun per open pull request stays cheap. A strict repo ruleset needs
an admin login the seat tokens lack, and it stays Kai's step if main goes red from a stale green (COI-708).
