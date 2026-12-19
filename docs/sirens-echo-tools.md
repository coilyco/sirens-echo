# Runtime MCP tools

Each source-controlled definition owns its MCP roster and optional issue tracker, and **no server name
or endpoint appears here**. Echo's carries a private tracker MCP: **Echo sends no credential to it**,
the separate workload holds the token. The coilyco definition reaches that same tracker MCP and
names no issue tracker, **so a write happens because the model chose a tool**: general-purpose
describes topic scope, not mutation authority.

## Tool loop

When a definition configures MCP servers, the harness opens every session, lists each published tool,
description, and input schema, exposes each model name as `<server>__<tool>`, sends those schemas with
the Agent Proxy request, executes valid model-requested tools, renders each result as text, appends the
calls and results, then continues. **An empty roster skips discovery and sends no tools.** Final
content can be an OpenAI-compatible string, text-part array, or text object.

The harness rejects empty, colliding, or overlong model-facing tool names; calls missing an identifier
or function name; calls to tools absent from the roster; arguments that are not JSON objects; a
response with neither tool calls nor content; and more than six rounds. **A
server that fails to connect or list contributes no tools and the turn goes on with the rest, named to
the model so it reports the gap.** Only an unreachable roster stops the turn, a name collision stays
fatal, an invocation failure ends the turn with the tool-failure notice, and an MCP error result is
grounded data the model self-corrects from **once**: an identical failed call is replayed, not re-made
(#943).

**route.jev calls its own endpoint when told to**: `SIRENS_ECHO_JEV_URL`, with `SIRENS_ECHO_JEV_API_KEY` as
a bearer token. Unset, it calls Agent Proxy with no key.

**route.jev can prune a server per turn**: one Jev answers below 0.5 for loses its tools, guidance, and
grounding from the answer's call, and a call to its tool is refused. **Only an explicit no prunes**, so a
skipped stage, fallback, or missing answer keeps all. `SIRENS_ECHO_JEV_DISABLE=server` disables it (#8139).
**It also picks one tool** (#8229): a choice per server over its tools, less
`SIRENS_ECHO_JEV_SKIP_TOOLS`, plus `no_tool`. A top pick at 0.9, no rival at 0.5
(`SIRENS_ECHO_JEV_GENERAL_SERVERS` never rival), and `SIRENS_ECHO_JEV_DIRECT_TOOLS` on answers from
the tool's `_meta` template and vocabulary. `SIRENS_ECHO_JEV_DISABLE=tool` disables it. An argument
marked `"evidence": true` adds the vocabulary names found in the message to the pick (COI-3279).

## Harness tools

Almost every tool Echo offers comes from a rostered MCP server. **A harness tool is the exception: the
harness itself answers the call.** A tool listing is held for an hour, so
`harness__refresh_tools` lets a model missing an expected tool say so. It marks every rostered
server for re-reading and dials nothing.

## The read_skill tool

**A skill's references left the prompt**, read on demand (#859). `SKILL.md` stays inline as the index,
and **a reference is fetchable unless it declares `inline: always`**, which the refusal-shaping ones do.

## The calculate tool

**Every number Echo produced herself was predicted rather than calculated** (#916), fine for "roughly a
third" and not for a total or a unit price. `calculate` evaluates `+ - * / ^`, parentheses and a
trailing `%`, and **nothing else**: the grammar has no identifiers and no calls, so no expression
reaches anything. **Exact rather than floating point**, so `0.1 + 0.2` is `0.3`, and a result that is
not a decimal is rounded **and says so**, the exact fraction beside it. The expression is echoed with
the answer.

## The fetch tool

A read-only HTTPS GET. It runs in the cluster, so unbounded it reaches the tailnet, other services' internals, and cloud metadata, and **the model is
precisely the component an attacker gets to talk to**. `SIRENS_ECHO_FETCH_HOSTS` is a comma-separated
allowlist, and **empty offers no tool at all**: no schema in the prompt, nothing to be talked into.

* **A wildcard covers subdomains and nothing else.** `*.mozilla.com` matches `www.mozilla.com` and
  `a.b.mozilla.com`, **not** `mozilla.com`, which is a separate entry. It is not a suffix test: the
  leading dot is part of the comparison, so `mozilla.com.evil.example` is refused, and a pattern with a
  misplaced or missing star matches nothing rather than everything.
* **Exact host match otherwise**, not a suffix, because `host.evil.example` is a different host a
  suffix check accepts and registering that domain costs an attacker nothing. **HTTPS only.**
* **Private addresses refused at dial time**, not by reading the URL, since an allowlisted hostname can
  resolve to an internal address. Loopback, private ranges, link-local, unspecified, and CGNAT all go.
  **CGNAT is named separately because Go's `IsPrivate` is RFC1918 only**, `100.64.0.0/10` being the
  tailnet.
* **One name may dial a private IPv4 address.** The cluster pins `eco.coilyco.ai` to kserv's LAN address
  (the router has no hairpin NAT), which the check above refuses. `SIRENS_ECHO_FETCH_LAN_HOSTS` lists
  **exact** hosts, never wildcards, that skip it for RFC1918 IPv4 only. Loopback, link-local,
  the tailnet and every IPv6 private address stay refused, and the host must still pass the allowlist.
* **A User-Agent from `SIRENS_ECHO_FETCH_USER_AGENT`**, unset meaning Go's default. Wikimedia refuses that
  default, and eco-app waits 8s for a market read only when the agent matches `bot` (COI-5111, COI-5346).
* **Redirects refused**: a redirect is a destination the allowlist never saw.
* **A page over the cap is marked, not silently cut.** The read takes one byte past the limit, and an
  oversize body returns what it got plus a truncation line, seam repaired to a rune boundary.
* **An HTML page leads with its preview tags.** `og:title`, `og:description`, `<title>` and the plain
  description are listed first, then the raw body follows unchanged. A client-rendered page holds its facts only there, and the
  generic description came first in the markup, so the model quoted it (COI-5380).
* **A media URL is described, not decoded**: a non-text content type returns its type and length, by shape not by a list (#1029).

**GET only.** A fetched page is untrusted text entering the prompt, and **the allowlist bounds where it
comes from, saying nothing about what it says**.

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
one further call asks for an answer from what was gathered, saying what could not be determined. A model that still asks for a withdrawn tool is asked for the answer again, twice at
most, before the turn ends with the rounds-spent notice.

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

## Public repository inventory

`list_public_repos` lists an organization's public repositories with description, URL, language, and
last update. `SIRENS_ECHO_REPO_INVENTORY_URL` and `..._ORG` switch it on, **either empty offering no
tool at all**.

**The read is unauthenticated**, with no `Authorization` header anywhere in `repoinventory.go` and a
test asserting none is sent. **That is the guarantee rather than a visibility filter**: an
unauthenticated request cannot see a private repository at all, and one arriving anyway is dropped.

The inventory comes from the forge API, not a mounted tree. The listing is capped, entries sort by
name, and the dialer is the fetch tool's.

`read_public_file` takes owner, repo, path, and an optional ref, with the same absence of a credential.
**A path climbing out of the repository is refused before any request is made, and each segment is
escaped separately so one carrying a slash cannot forge one.** Output is capped and says so when it
cuts. **Neither tool writes.**
