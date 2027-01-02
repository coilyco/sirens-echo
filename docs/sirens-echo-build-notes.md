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

THE BUNDLE CHECK is `just role-load`. It loads every bundle under `agent/bundles` through the same loader
and prompt validators the service uses, so a bundle that cannot make a valid prompt fails in seconds. The
Dockerfile's build stage runs the same check before the image is assembled.

This repository is public, so every job runs on a GitHub-hosted runner (COI-3096), and CI runs `just pre-commit-all`.

## `agent/bundles`

The last composed pack, committed as a plain tree (COI-4978, decision 3 option A). Nothing composes it
now: agent-compose, `roles.kdl`, the stage script and the catalogue pin are gone, so a persona or skill
edit is an edit to these files. `SIRENS_ECHO_ROLE` picks the directory a deployment loads, and the loader
is unchanged (`internal/community/rolebundle.go`, `skillpack.go`).

* `librarian` is the community persona authored in this repository, committed as composed. It is not
  deployed, and it keeps its role skill and three personalities because they are the community's own.
* `prod-manager` is the role the deployment names. Its composed pack was the core roster charter plus
  two personalities, text that lives in a private repository, so it is **not** committed here. The bundle
  is a minimal card and one skill, `community-seat`. The card keeps the strings `prompt.go` anchors a
  composed profile on (`Agent-compose assigned`, `## Personality meld`, `**Role skill //`), which are
  stale wording to move when the anchors do.
* `prod-manager/content/skills/coilyco-voice` is **generated, not edited**: three public-safe voice skills
  rendered from the private voice source by its `export-echo-skills` verb, with one private repo name scrubbed
  (COI-1160). A change there is made upstream and re-rendered, and the source's `--check` fails on drift.
* `TestCommittedBundlesLoadAndValidate` holds the tree to the loader and fails if a `roster:core` skill
  is committed.

## CI tests the merge with current main

A pull request's jobs check out its head and merge `origin/main` (`.github/actions/merge-main`), so each
run tests the merge as main stands when the run starts. After every push to main, `rerun-open-prs` re-runs
each open pull request's finished `ci` run, which merges the main that just landed. A run still queued
takes main when its own checkout starts. `ci` takes about 2 minutes (median 119s, max 508s over 31
successful runs on 2026-12-27), so a rerun per open pull request stays cheap. A strict repo ruleset needs
an admin login the seat tokens lack, and it stays Kai's step if main goes red from a stale green (COI-708).
