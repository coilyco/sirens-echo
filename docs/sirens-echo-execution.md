# Turns past the reply

What a turn promises, what it must not claim, and what a restart does to it. The job runner runs the `echo` kind only: the repository-checkout kind and its `ward` runner were removed (COI-5490).

## Work continuing past the turn

`Sirens Echo will keep watching the server` is not a claim about the past, **so none of the grounding
gates read it**, and no tool call can ground it either. A turn ends when the reply is sent and this
runtime holds no scheduler, **so the promise names something no code will ever do**, and the
member-visible outcome is someone waiting for a message that is never coming, **which reads as being
ignored rather than as a failure**.

It requires a named subject followed by `is now` or `will`, so `Sirens Echo will not keep watching the
server` does not match and neither does prose about the game world. **A grounding error fails the turn
with no repair loop, so under-firing is the correct direction.** **The verb list is the second bound and
it was too narrow**, built from the promise-to-keep-watching defect, so `Sirens Echo is now searching
the tracker` escaped with the right subject and tense and no matching verb; `search`, `look up`,
`query`, `retrieve`, and `fetch` were added for #341 at zero false positives across twelve correct
replies. **The subjectless form still escapes**, and **requiring the subject is what keeps `The Eco app
is now tracking prices` clean**. English-only, inherited from the gate's pattern (issue 253).

## Duplicate work

**A claim reserves an issue number. The collision surface is files**, and two issue numbers can point at
one function, so claiming correctly does not stop two agents building the same change (#552, #690).
Measured across one seat in ninety minutes, six changes were built and beaten, **every one claimed on
its issue first with no claim jumped**. **The gap is two to five minutes**: in each case the competing
change merged **after** the branch was cut and **before** the push, **so the guard is not a better
claim, it is a fresher read**. Fetch `origin/main` immediately before the first edit, because
**branching is not close enough when the base moves several times an hour**, and look for the thing
before building it.

## Shutdown

**A restart is not a failure, and a member whose turn it interrupts is entitled to hear which one it
was.** SIGTERM reached the HTTP listener and nothing else, every Discord turn being rooted at
`context.Background()`, **so shutdown could not see one, wait for one, or tell one to stop**. They now
descend from a root the service owns, and shutdown goes one way: stop admitting; wait out the grace;
cancel the rest **naming the restart as the cause**; let them send their notice **while the gateway is
still open**; then close the session, the MCP connections, and the job runner. **That close was always
last. What was missing is everything above it.**

Only `context.Cause` separates a restart from a deleted message: `service restarting, retry shortly` is
actionable where `turn timed out` **would blame the member's question for a deploy**. The metric splits
on `shutdown` rather than `stage_failed`, **so a rollout does not read as an outage**. The 15 second
`SIRENS_ECHO_SHUTDOWN_GRACE` is what fits the pod's kill window.

## The turns the drain cannot reach

The grace rescues only quick turns against a p95 of 182 seconds, and sees nothing of a SIGKILL or an OOM
kill. **The loss is structural, so the goal is making it visible** (sirens-echo#989).

So the mark is written at the **start**, a shutdown-time write depending on the least reliable moment in
the process's life and catching only the graceful case. A turn records itself before its first model
call, keyed by the message id and carrying the channel, the author, the start, and **a random identity
for the run that wrote it**, then clears it when the turn ends, success and failure alike. **The next
boot sweeps every record another run left**, which is why the tests name no signal.

A swept record lands on `sirens_echo.turns` as `outcome=interrupted`, **the counter an ordinary turn
already lands on**, with no duration sample, and a reply tells the room the summon was dropped. Taking and clearing is one step,
**so a second boot cannot repeat it**, and it never re-answers, a replay risking the double answer
`Recreate` exists to prevent. The log follows the store already selected.
