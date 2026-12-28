# Fetch tool

The harness tool that reaches outside the cluster, split from [runtime MCP tools](sirens-echo-tools.md). It is
off unless its allowlist is set.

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
* **A host a site challenges is read through the web fetch service.** `SIRENS_ECHO_FETCH_GATEWAY_HOSTS` names
  allowlisted hosts and `SIRENS_ECHO_FETCH_GATEWAY_URL` the in-cluster web service's `/mcp`. A listed host calls that
  service's fetch tool instead of dialling, and a failure there stays a failure (COI-6110). Echo gains no tool,
  every other host keeps the direct dial, and either variable empty turns it off.
* **Redirects refused**: a redirect is a destination the allowlist never saw.
* **A page over the cap is marked, not silently cut.** The read takes one byte past the limit, and an
  oversize body returns what it got plus a truncation line, seam repaired to a rune boundary.
* **An HTML page leads with its preview tags.** `og:title`, `og:description`, `<title>` and the plain
  description are listed first, then the raw body follows unchanged. A client-rendered page holds its facts only there, and the
  generic description came first in the markup, so the model quoted it (COI-5380).
* **A media URL is described, not decoded**: a non-text content type returns its type and length, by shape not by a list (#1029).
* **An error, challenge or near-empty page backs no claim.** A status of 400 or more, a challenge page, or a body
  under `SIRENS_ECHO_FETCH_MIN_BODY` bytes is unusable. A URL answering unusably `SIRENS_ECHO_FETCH_UNUSABLE_REPEATS`
  times is withdrawn with every tool (COI-5973), and a reply owning "general knowledge" is checked as if no tool ran (COI-2064).

**GET only.** A fetched page is untrusted text entering the prompt, and **the allowlist bounds where it
comes from, saying nothing about what it says**.

## A scoped absence is still an absence

"Eco does not appear to have a wage system documented on the wiki" (COI-6170) names Eco as the subject, so
it is checked as an absence claim. The scope words (wiki, documented, page) are not claim terms, because any
wiki page names them and would back any claim. Hedges ("does not appear to", "may not exist") count too.
The allowed form has the pages as the subject: "the pages I read do not mention wages".

**What a page said is logged** (COI-6251). The `mcp.tool.result` event carries `result_head`, the scrubbed
head of a fetched page, and a reply that passes an absence check carries `response.absence.backing` on the
`response.validate` span: the tool and first line that held a claim term.

**A claim is backed by its mechanic noun** (COI-6251). Presence and absence checks take the claimed noun
phrase up to where it starts describing ("a wage system tied to its economy" claims wages), and a result backs
it only by naming that noun as a word with its plural or past form, or as CamelCase. A generic word of the
claim, such as "economy" in a link, backs nothing.

**An HTTP error status is an error result** (COI-6260). A 4xx or 5xx answer reaches the model as a
tool error naming the status, never as the page body, so a wiki's "no text in this page" 404 cannot be
read as a page that exists and is empty. The tool outcome logs as failed.
The text says what the status means (COI-6286): 404 and 410 no page there, 401 and 403 a refusal with a page that may
exist, 429 and 5xx a server that cannot answer now, so a 403 never reads as a missing page or a blocked host.

**An absence said as a contrast is an absence** (COI-6263). In a sentence naming Eco, ", not wages" claims
wages absent and needs a result naming the noun. A tail opening on a manner word ("not by the server") is
left alone, and so is a hedged "may not exist" about a page, URL or address, which is the fetch notice's own wording.
A tail "a ... feature", "mechanic" or "system" ("not a game-mandated wages feature", COI-6285) is gated on the
whole reply naming Eco, since its own sentence often does not.
A hedged "may not exist" whose subject ends in page, URL, link or address is the fetch notice's wording and ships
(COI-6297), and "no evidence that Eco has wages" opens an unconfirmed claim like "whether" does. The 404 and 403
text ends "asking for the same address again returns the same answer", since a model repeated a 404 until tools were withdrawn.

**A statement attributed to a source needs a fetch of it** (COI-6262, `grounding.unfetched_source`). "The Steam
store page does not mention wages" needs a usable `fetch_url` whose URL host or path holds a distinctive word of
that name. `SIRENS_ECHO_SOURCE_HOSTS` (`name=host,name=host`) adds hosts where the two differ, and a configured
name alone is also read as a source. "Players say", "the pages read" and a source read by another tool are not checked.

**Two more absence openings are absences** (COI-6271). "There's no native X" and "There're no" read like "There is no",
and a sentence opening "No built-in|native|in-game|standard|vanilla X in Eco" needs a result naming X, 404 pages excluded.
