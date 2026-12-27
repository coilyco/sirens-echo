# Runtime MCP tools

Each source-controlled definition owns its MCP roster, and **no server name or endpoint appears
here**. No definition names an issue tracker, **so a write happens because the model chose a tool**:
general-purpose describes topic scope, not mutation authority.

## Tool loop

When a definition configures MCP servers, the harness opens every session, lists each published tool,
description, and input schema, exposes each model name as `<server>__<tool>`, sends those schemas with
the model request, executes valid model-requested tools, renders each result as text, appends the
calls and results, then continues. **An empty roster skips discovery and sends no tools.** Final
content can be an OpenAI-compatible string, text-part array, or text object.

The harness rejects empty, colliding, or overlong model-facing tool names; calls missing an identifier
or function name; calls to tools absent from the roster; arguments that are not JSON objects; a
response with neither tool calls nor content; and more than `SIRENS_ECHO_TOOL_ROUNDS` rounds. **A
server that fails to connect or list contributes no tools and the turn goes on with the rest, named to
the model so it reports the gap.** Only an unreachable roster stops the turn, a name collision stays
fatal, an invocation failure ends the turn with the tool-failure notice, and an MCP error result is
grounded data the model self-corrects from **once**: an identical failed call is replayed, not re-made
(#943).

**route.jev calls its own endpoint when told to**: `SIRENS_ECHO_JEV_URL`, with `SIRENS_ECHO_JEV_API_KEY` as
a bearer token. Unset, it calls the model backend with no key.

**route.jev can prune a server per turn**: one Jev answers below 0.5 for loses its tools, guidance, and
grounding from the answer's call, and a call to its tool is refused. **Only an explicit no prunes**, so a
skipped stage, fallback, or missing answer keeps all. `SIRENS_ECHO_JEV_DISABLE=server` disables it (#8139).
**It also picks one tool** (#8229): a choice per server over its tools, less
`SIRENS_ECHO_JEV_SKIP_TOOLS`, plus `no_tool`. A top pick at 0.9, no rival at 0.5
(`SIRENS_ECHO_JEV_GENERAL_SERVERS` never rival), and `SIRENS_ECHO_JEV_DIRECT_TOOLS` on answers from
the tool's `_meta` template and vocabulary. On Discord an item answer with no stage also attaches eco-app's card for it (`SIRENS_ECHO_FACT_IMAGE_BASE`, at most `SIRENS_ECHO_REPLY_CARD_LIMIT` per reply, else text alone, never on HTTP or MCP). `SIRENS_ECHO_JEV_DISABLE=tool` disables it. An argument
marked `"evidence": true` adds the vocabulary names found in the message to the pick (COI-3279).

**A direct answer covers every item a list names** (COI-2477): one call and reply each. A tie lists.
A unique match lists when only connectors (and, or, vs, plus, with, comma, ampersand) sit between items, so
"iron bar, gold" answers both and "sell iron bar for gold" one. A short name after a connector that the
vocabulary lacks gets the tool's not-found line, the rest still answered. Past `SIRENS_ECHO_DIRECT_ITEMS`: model.

**The room is a topic hint** (COI-5400): `SIRENS_ECHO_TOPIC_HINTS` is a comma list of
`<channel or category id>=<game name>`, so a message in an eco channel leans Eco and one under a seed
category leans SEED. The most specific mapped place wins, a thread reads as its parent channel, and a
bad entry fails startup. The hint reaches the turn context and the `focus` and `server:` questions
of route.jev, and the span carries `jev.topic.game` and `jev.topic.source` (`channel` or `category`).
**It gates nothing**: no question is dropped and no tool pruned, so a SEED question in an eco channel
still reaches SEED tools. Unset adds no hint, and an HTTP turn has no room.

## Harness tools

Almost every tool Echo offers comes from a rostered MCP server. **A harness tool is the exception: the
harness itself answers the call.** A tool listing is held for an hour, so
`harness__refresh_tools` lets a model missing an expected tool say so. It marks every rostered
server for re-reading and dials nothing. `schedule__weekend_spread`: [spread](sirens-echo-weekend-spread.md).

## The read_skill tool

**A skill's references left the prompt**, read on demand (#859). `SKILL.md` stays inline as the index,
and **a reference is fetchable unless it declares `inline: always`**, which the refusal-shaping ones do.

## The calculate tool

**Every number Echo produced herself was predicted rather than calculated** (#916). `calculate` evaluates `+ - * / ^`, parentheses and a
trailing `%`, and **nothing else**: the grammar has no identifiers and no calls, so no expression
reaches anything. **Exact rather than floating point**, so `0.1 + 0.2` is `0.3`, and a result that is
not a decimal is rounded **and says so**, the exact fraction beside it. The expression is echoed with
the answer.

## What happens to a large result

One tool result is capped at 8 KiB before it re-enters the prompt, bounding parallel calls. The full result stays on the executed-tool record for
telemetry and grounding, and only the capped copy reaches the model. **An image, audio, or file blob is
replaced by a notice first**, so its base64 is never cut into the prompt (COI-1835).

When a result is trimmed and the deployment mounts a scratchpad, the runtime writes the whole result
there and appends a line naming the file and the true byte count, so the model can `scratch_read` it.
**The save goes through the `scratch_write` tool rather than the filesystem**, so path confinement, the
limit, quota, and attribution apply as for a model-requested write, and
saves are numbered per turn so a second call to the same tool cannot overwrite the first. **Every
failure falls back rather than failing the turn**: no scratchpad, a result over the per-file limit, or
a partition at quota each leave a trimmed result carrying the truncation marker. The file name is built from the tool's own name, letters, digits, hyphen, and underscore only, under a single `tool-output` directory, because **a tool name is
server-supplied and can never reach the filesystem as a path**.

**A spent tool budget answers rather than discards.** The tools are withdrawn after the last round and
one further call asks for an answer from the results, naming what is unknown. A model still asking for a withdrawn tool is asked again, twice at
most, before the turn ends with a [summary](sirens-echo-limit-summary.md) or the fixed notice.

**A model repeating one call is stopped early.** A call identical to the one before it is answered
with a stub and not run. After `SIRENS_ECHO_STUCK_ROUNDS` rounds in a row where no call ran, the
tools are withdrawn the same way, so a looping model spends two rounds and not the rest of the
budget (COI-5347, a trace that spent eight).

**A message that is only a one-word store name is that store's shelf.** A server leaves one-word store
names out of its store vocabulary, since the word would match a store wherever it appears, so a
follow-up like "What about Ase'eed ?" named no store and reached the model as a question about the
previous item. The harness reads the one-word tail of each owner form ("coilysiren's Ase'eed"), and
when the message is only that name after follow-up words and a summoning mention, and no other
argument's vocabulary holds it, it sets the tool pick to that tool over Jev's answer and fills the
argument, so the turn answers with no model call (COI-5375). `route.bare_name` logs when it fires.

**A tool that keeps failing stops being called.** A call identical to one that already failed this
turn is answered from that failure. After `SIRENS_ECHO_TOOL_FAILURES` failed calls to one tool,
whatever their arguments, the tool answers with a notice and is not run, so a model hunting for a
page it cannot reach stops after three tries and not twelve rounds (COI-5385). Other tools still run.

A failed read repeats once: [tool retry](sirens-echo-tool-retry.md).

The `fetch` tool is in [fetch tool](sirens-echo-fetch-tool.md).
