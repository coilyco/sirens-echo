# Fetch and public repository tools

The two harness tools that reach outside the cluster, split from [runtime MCP tools](sirens-echo-tools.md). Both are
off unless their allowlist or URL is set.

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
