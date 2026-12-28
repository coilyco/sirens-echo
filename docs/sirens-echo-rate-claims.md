# Rate claims

`grounding.rate_claim` refuses a sentence that pairs a rate word (`rate`, `tax`, `fee`, `tariff`,
`percent`, `%`) with a figure that no source carries (COI-6197, trace 9d561de6: a made-up guild fee and
rate shipped through every claim-phrase check). It keys on evidence, so no wording of the claim avoids it.

* **Backing** - a figure counts only on an evidence line that also holds a rate word or a word of the
  claim sentence. Evidence is a successful tool result (a usable fetch page counts, a 404 does not) or the
  turn's supplied text. A line is a sentence, a text line, or a flat JSON object, so a 10 on a date, a range or
  a row limit backs nothing (probe a1cc6a09). A table row backs its figure for its own subject only.
  `1,000` and `1000` are one figure, and `10` is not found inside `100`.
* **Outside it** - prices and counts, since a sentence needs a rate word. A trade answer is untouched.
* **A rounded or derived figure is refused**, because its digits are not in the evidence. "About 10%"
  from a source saying 0.098 is a refusal, and the retry or the block cut handles it.
* **A refusal before any tool ran earns the grounding retry**, so the model can fetch the wiki first.
  The rule is redactable, so one sentence's block goes and the rest ships.

Code: `internal/community/rateclaim.go`. Tests: `rateclaim_test.go`.

**A dangling rate goes with its claim.** When redaction removes a mechanic claim, a kept block with no
figure that refers to "the (default) rate", "the tax" or "this setting" goes too, since its antecedent is
gone (COI-6237). Removals stay under the existing cap, so a reply that would need more is refused whole.

**A figure's claim words come from the window around it.** Only content words within five words of the
figure name what it measures, and scaffolding words (server, list, likely, running, rule, reference) name
nothing, so a line sharing one with the sentence cannot back a figure (COI-6237, trace c7d5771e). Each
backed figure's source, a tool name or `supplied`, is recorded as `response.rate_figure.backers` on the
`response.validate` span.
