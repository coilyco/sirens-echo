---
doc_goal: State how an operator posts or forwards a Discord message through the private ingress, and how PreventGuard repeal alerts are extended.
---
# Posting and forwarding a message

`POST /v1/message` posts `{"channel","content"}` verbatim to a Discord channel as the bot, and
`POST /v1/forward` sends `{"from","message_id","to"}` (optional `thread_id`) as a native Discord forward,
author and attachments intact. Neither has a credential, a model, or a grounding or content gate. **The
allowlist and the mention policy are the whole boundary.** The model cannot call either.

* **Allowlist.** `SIRENS_ECHO_MESSAGE_CHANNEL_<SLUG>` holds a channel id. The caller's `channel` loses one
  leading `#`, is upper-cased, and `-` becomes `_`, so `gaming-arpgs` reads `..._GAMING_ARPGS`. Read at
  startup: empty reaches nothing, a non-numeric id stops the boot. Anything else is `403` naming the slug
  sent, never the variables. A forward resolves both `from` and `to` here.
* **Threads.** A thread id is not durable config, so a forward's `thread_id` is admitted only when Discord
  reports it as a thread under the `to` channel, which is how a forum post is reached. Else `403`.
* **Send.** `allowed_mentions.parse` is empty, so `@everyone` arrives as text. Send Unicode emoji, since
  Discord does not expand `:x:` in bot content. Content over `SIRENS_ECHO_REPLY_LIMIT` is `400`.
* **Refusals.** `405`, `400` for a bad or blank body or a non-id, `502` for a Discord failure (status and
  code logged, no body), `503` with Discord off. `httpmessage_test.go` and `httpforward_test.go` assert each.
  A refused destination logs `sirens_echo.message.channel_not_allowed` and a Discord loss `sirens_echo.message.send_failed`.
* **Rate.** Posts and forwards into one channel share a bucket, `SIRENS_ECHO_RATE_MESSAGE` (`10/10s`, or
  `off`), apart from the turn limits in [admission](sirens-echo-admission.md). Past it the call is `429` with
  `Retry-After` and nothing is sent. The caller must retry, because the message is not held.

## PreventGuard repeal alerts

The Eco mod PreventGuard repeals a law that misuses Prevent and posts one line here. A bare line gave the
player nothing to fix, so a line shaped exactly like that alert is **followed** by the law's text and the
rule it broke (COI-5150). Any other content still posts verbatim and alone.

* **Order.** The original line posts first and unchanged, then the response returns, then the rest follows
  detached. A slow read never delays the mod's ten second wait or loses the alert.
* **What follows.** The law's full plain text in code fences (split across messages on line breaks, never cut),
  then `Rule broken` naming the section, then `How to fix` with the condition to add. No model writes any of it.
  The fences keep a player's law text inert.
* **Where the text comes from.** `SIRENS_ECHO_LAW_TEXT_URL` is the base of eco-app, whose
  `/preview/law.json?name=&state=Removed` reads Eco's web API, which lists Removed laws. The game server and
  PreventGuard are untouched. Empty posts the alert alone. `SIRENS_ECHO_LAW_TEXT_TIMEOUT` bounds the read.
* **The section is read from rendered text.** The mod judges the law's object tree and this reads the text Eco
  shows, so it flags a section with a Prevent and no `not` condition on ownership. When the text shows none, the
  message says it could not place the section and lists where a Prevent appears. Same-name laws resolve to the
  newest id and say how many shared the name.
* **The newer exemptions wait on a flag.** `SIRENS_ECHO_PREVENTGUARD_EXEMPTIONS` (default off, COI-5350)
  adds the claim and endangered-species exemptions to `How to fix` and leaves such sections out of `Rule broken`.
  Turn it on in the restart that loads them in the mod, because earlier it tells players to write laws that
  live still repeals. A species section is read from rendered text, so a `Not` or an `Any` set around the
  population condition is not told apart and leaves that section unnamed rather than misnamed.
* **A claim section is left out only with `Claiming Land` or `On Unowned Land`** (COI-5203), as a line of its own in
  every Prevent block's If, none in an else branch and none beside an `or` line. A district alone is named. Eco 14.3.2
  renders `On Unowned Land` as lowercase `on unowned land`, an Any set as `or` lines, and a second block as an else.
* **A failed read** still posts `Law text unavailable` with the reason, then the rule and the fix, which come
  from the alert's reason string alone.

See also [transports and re-export](sirens-echo-transports.md), which shares the private listener.

## Filing from Discord

Two tools in the `filing` server, in process, each off until its switch is set.

* **`file_ticket`** creates one tracker record through the fleet's Linear gateway and returns its reference.
  **Administrators only**: Discord's Administrator permission on the message author (the owner holds it), or
  a user under the guild's `admin_users`. Other members never see the tool, and a call in a turn with no
  administrator is refused again at call time. Needs `SIRENS_ECHO_LINEAR_MCP_URL` and `SIRENS_ECHO_LINEAR_TEAM`,
  with `SIRENS_ECHO_LINEAR_LABEL` optional. Only `CreateIssue` is called.
* **`file_suggestion`** opens a post in the suggestions forum, credited to the member, and **is never a
  tracker record**. Any member may ask. Needs `SIRENS_ECHO_SUGGESTIONS_FORUM_ID` (plus `SIRENS_ECHO_SUGGESTIONS_TAG_ID` when the forum requires a tag) and the bot's permission to
  post there. One member gets `SIRENS_ECHO_SUGGESTIONS_PER_HOUR` posts an hour.

The audit line is the log message `sirens_echo.ticket.filed` with the requester and the reference. A refusal
logs `sirens_echo.ticket.refused`, a failed write `sirens_echo.ticket.failed` or `sirens_echo.suggestion.failed`,
and a failed write says nothing was filed. A probe turn is read-only and gets neither tool.
