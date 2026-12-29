# Draft snippets in response events

A response check that refuses a reply used to leave sizes and a rule name, so a refusal could not be
reproduced from its trace (COI-6185, traces 08568d63, 4147bf5f and 5a9c72d4).

The head of the draft is now an attribute, cut on a rune at `SIRENS_ECHO_REPLY_SNIPPET_RUNES` (default 2400,
replies run to about 2000 runes):

- `draft` on `model.response.refused`, `model.response.repair`, `model.response.grounding_retry` and
  `model.response.shipped` is the scrubbed head of the refused or quality-shipped draft.
- `draft` and `repaired` on `model.response.repair.guarded` hold the pair when a repaired reply drops a draft's question and answers nothing (no digit, and no looked-up word the draft lacked). That turn fails to the receipt notice and ships no instruction (COI-6329).
- An ordinary reply that says one line three times is refused as `repeated_line` and repaired once. If the repair still loops, the turn ends on the receipt notice instead of shipping the cut of it (COI-6330).
- A reply a gating check refuses whole after lookups ran ends on a notice plus the receipt of those lookups, not the bare "reply blocked, rephrase". The event is `turn.stage.failed` with `reason=reply_blocked` (COI-6096).
- A repair that stays refused after lookups ran fails the turn with the receipt notice too, keeping `reason=response_repair_exhausted` on `turn.stage.failed` (COI-6356).
- A reply that passed every check stays metadata-only in the logs (`TestRunTurn...ReplyTrace` guards it), since
  Discord already holds it.

A refused draft was never posted and can quote a member, so the snippet is scrubbed before it is cut: Discord user,
role and channel mentions and bare `@handle` become placeholders, double-quoted spans and blockquote lines become
`[quoted]` (the tool trailer line stays), and store and item names stay since they are the evidence.
