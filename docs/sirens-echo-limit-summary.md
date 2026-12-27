# A limit earns one summary turn

**A timeout or the tool limit earns one summary turn** (COI-635). Before this, a turn ended by its
deadline or by an exhausted tool allowance said a fixed notice and dropped everything it had gathered,
so a member's follow-up started from nothing.

`ProxyClient.Complete` now returns the settled transcript inside the error, as a `LimitState` that
unwraps to the same cause. A tool call whose results never arrived is cut off first, since a request
carrying one is malformed. `Agent.failTurn` then makes one call through `SummarizeLimit`:

* **No tools** are offered, so the turn cannot start more work.
* **Bounded three ways**: `SIRENS_ECHO_LIMIT_SUMMARY_TOKENS` (500), `SIRENS_ECHO_LIMIT_SUMMARY_RUNES` (1500)
  and `SIRENS_ECHO_LIMIT_SUMMARY_TIMEOUT` (20s), on a context detached from the spent turn.
* **Checked** by the same response check as any reply.
* **One attempt.** A failed, empty or refused summary keeps the fixed notice, which is the fallback.

Only the causes `failureCause` reads as a timeout or the tool limit qualify. A silent model, a tool
failure, a restart and any backend error keep their own notices. The summary posts as a notice does,
unthreaded, with the trace line, so it lands in the channel history a follow-up reads.
