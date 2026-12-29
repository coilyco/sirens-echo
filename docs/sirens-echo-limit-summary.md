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
* **One attempt, four named failures** (COI-6240). The event names `limit_summary_length` (reasoning spent the cap), `limit_summary_tool_calls` (a call where none was offered), `limit_summary_refused` (the response check) or `limit_summary_empty`, never `unlabelled`. A refused summary also logs `refused_by` (the check, as `response.check` spells it), `refused` and the scrubbed `draft` (COI-6248). A summary refused only by a quality check (`response_style`) ships and logs `response.check.shipped`, as a normal reply does. A gating check still falls back to the receipt. The call logs `turn.limit.summary.measured` (finish reason, reasoning bytes, content bytes, cap), sizes only, and asks for two sentences with no planning first (COI-6248).
* **A flat transcript** (COI-6248 steps 4 and 4b). The call reads the turn's opening messages and one block of prose lines ("Lookup 3 ran eco.find_trade with {...} and succeeded. What it gave back, first 4000 of 9000 bytes:"), never the tool-call history or earlier reasoning. Each result is cut at `SIRENS_ECHO_LIMIT_SUMMARY_RESULT_BYTES` (4000). The notice says not to copy a result. The first block, `label (ok) args` lines, was copied to members by 3 of 5 summaries, so the `tool_result_echo` check now refuses any reply with such a line. The response check still runs against the full results, and `turn.limit.summary.measured` logs `input_bytes`.
* **Cut or looping text falls back** (COI-6248). A summary that finished on `length` is `limit_summary_length` even with text, and one that says a line three times (compared without markup or case) is refused as `repeated_line`. A tool name followed by JSON arguments (`eco-game.get_stores with {"limit": 0}`) is refused as `tool_call_line`, while a plan in plain words is allowed (COI-6308). A `{{phrase:key}}` or react mark in a summary is refused as `invocation_marker`, since a summary renders neither (COI-6303).
* **A failed summary after results lists what ran.** The reply is a harness notice naming the limit plus the tool receipt, so it cannot pass for model words. With nothing gathered the fixed notice stays.

Only the causes `failureCause` reads as a timeout, the tool limit or a spent output budget qualify (the budget case was added in COI-6095, and its request may be too long to answer, which keeps the fixed notice). A silent model, a tool
failure, a restart and any backend error keep their own notices. The summary posts as a notice does,
unthreaded, with the trace line, so it lands in the channel history a follow-up reads.

## What keeps a turn from reaching a limit (COI-6095)

* **A call cap per tool**: `SIRENS_ECHO_TOOL_CALLS_PER_TOOL` (12). A call past it is not run, gets a stub, and
  withdraws tools, so 67 `find_trade` reads in one turn cannot fill the context (trace 3d1ce2c5 ended at 353 KB).
* **An over-length reply always trims**: whole blocks first, then a lone oversize block cut at its last sentence
  or word, with the notice. A style miss no longer vetoes the trim, since it ships on a short reply too.
