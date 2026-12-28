# Rate claims

`grounding.rate_claim` refuses a sentence that pairs a rate word (`rate`, `tax`, `fee`, `tariff`,
`percent`, `%`) with a figure that no source carries (COI-6197, trace 9d561de6: a made-up guild fee and
rate shipped through every claim-phrase check). It keys on evidence, so no wording of the claim avoids it.

* **Backing** - the figure, as a whole number, occurs in a successful tool result (a usable fetch page
  counts, a 404 does not) or in the turn's supplied text (system text, reference, context, the member's
  message). `1,000` and `1000` are one figure, and `10` is not found inside `100`.
* **Outside it** - prices and counts, since a sentence needs a rate word. A trade answer is untouched.
* **A rounded or derived figure is refused**, because its digits are not in the evidence. "About 10%"
  from a source saying 0.098 is a refusal, and the retry or the block cut handles it.
* **A refusal before any tool ran earns the grounding retry**, so the model can fetch the wiki first.
  The rule is redactable, so one sentence's block goes and the rest ships.

Code: `internal/community/rateclaim.go`. Tests: `rateclaim_test.go`.
