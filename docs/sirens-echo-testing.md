# Testing and the lanes

The pre-push gate, what a skip costs, how a sweep stays comparable, and how a merge names its work.

## The pre-push gate

`just gate` runs CI's checks in CI's order, all but `just race`: `build`, `policy-check`, `vet`, `test`,
`test-skips`, `pre-commit`. **It exists because five separate habits is four too many**: `vet`, `test`,
and `build` all pass on a tree that CI rejects, **so an engineer who runs the obvious verbs still learns
about a violation from a red `main`**. **Pre-commit runs last because its hooks are fixers** that
rewrite files, **so running it first would check a tree that no longer exists by the time the others
finish**. The race detector runs in its own CI job over the concurrent packages, because it roughly
doubles test time. **The gate does not stand in for the commit hook**: `git commit` does not invoke `pre-commit` unless
someone has run `pre-commit install`, and this repository is worked from task-scoped temporary clones
that start without hooks. `just setup` installs them and `scripts/task.sh` installs a missing hook
before running any verb it carries, though recipes naming their tool directly in the justfile never
reach that code (issue 305).

**A file git has never seen.** Several hooks enumerate git's own file list rather than the paths
pre-commit hands them, **so `--all-files` means every *tracked* file**, and a file that has never been
added is invisible to them, **which made the gate green on a tree the commit then rejected**. The new
file is the most likely thing in a change to carry a fresh violation, **so this was the case the gate
most needed to cover and the one it silently did not**. The gate therefore marks every untracked,
non-ignored file with `git add --intent-to-add` before the hooks run, **intent only, no content
staged**, and the marks are removed however the run exits **so a red gate leaves the index exactly as it
was found**.

## Every skip is a reviewed line

**A skipped test and a passing test print the same word and exit the same way**, and nothing counts how
many tests ran, **so a guard can stop running for months without anyone learning**. Two guards were
found unguarded at once, and deleting the thing each protected left the suite green. **The sharper case
was disabled by a correct, unrelated fix**: every other reference to a renamed path was updated, **and
only the one wrapped in a skip swallowed its error rather than failing**.

**The check runs on what fires, not on what is written.** A source scan for `t.Skip` would not have
caught either, because both carried their skip from the day they were written: **what changed was the
skip starting to fire**. So `just test-skips` runs the suite verbose, collects the tests that actually
emitted a skip, and compares that set to `scripts/test-skips.allow`. **It fails in both directions**: an
unreviewed skip fails, and **a stale allowlist entry fails too, which is not optional**, since an entry
that no longer fires reads as a known exception forever **and nobody deletes a line that is not
hurting**. **An allowlist rather than a count**, because a count is a number someone bumps **and a name
is a line someone has to write a reason next to**.

## The merge lane

The closing-reference convention assumed a same-repo Forgejo issue; `has_issues: false` means
none exists to close. **The pull request body is the motivating record's `COI-<n>` ref plus one line**,
the reasoning goes on that record, and the record is closed as its own step - no keyword does it
for you. The AGit push-option path (`refs/for/main`) was Forgejo's mechanism and
retired with Forgejo on 2026-11-01. Push a task branch, then `gh pr create --repo coilyco/sirens-echo` and
`gh pr merge <number> --repo coilyco/sirens-echo --squash` once it is green.
