# Partial list claims and phantom store names

`grounding.partial_list` refuses a reply that says part of a shelf is "not shown", "omitted" or "left out" when
three things hold. No lookup in the turn was cut by the tool-result bound (`ExecutedTool.Truncated`), the
`find_trade` results held more distinct items than the reply names, and listing the missing items at the reply's own
cost per listed item would have fitted the length limit (1800 less the receipt, floor 400). A reply with no room left
keeps its claim, because saying the rest was left out is then true.

It gets the same one retry with tools offered as the other grounding rules (`model.response.grounding_retry`), then
the repair round. It is not redactable, because removing the claim would leave a short list that reads as complete.

Seen as COI-6354, trace 878e028b: 2 of 14 in-stock lines under "aren't shown in this summary" on a 9623 byte result
that the 16384 byte bound never cut.

## Phantom store names

`grounding.phantom_store` refuses a reply that tells the member a quoted store `does not exist` (or that `no store is
named` it) when the quoted name is one the member never wrote and a store shelf was read all the same. That name is the
model's own wrong `find_trade` argument, and the reply shows it to the member as theirs. It runs after the other grounding rules,
with the member's message and the conversation context, and fires only when every one of these holds.

* **Quoted claim.** The reply says `Store "X" does not exist` (also `store name` or `store named`, and `doesn't exist`), or
  `no store is named "X"`, with the name in double quotes, curly quotes or backticks.
* **Not the member's word.** X, folded to letters and digits (so a possessive or a space never splits a spelling), is
  not part of the member's message or context. A store the member did name may be called absent.
* **A shelf was read.** Some `find_trade` result holds `forSale` or `wanted` rows, so the store the member meant exists.
  A reply built on a real miss (no rows) stays.

**Blamed input.** The same rule refuses a reply that puts the miss on the member (`you typed`, `your spelling`, `your
input`, `doesn't match exactly`, `you meant`, `did you mean`) when a shelf was read and the member wrote a store it
returned (`byStore`). Written means the whole store name, or the owner handle (the text before `'s `) as a word of its own, case-insensitive. `itemthejaxx` does not count as `thejaxx`, so a glued spelling may
still be pointed out. The retry prompt says to answer from the shelf and not suggest they typed it wrong. A reply with
no shelf read, such as `No store matched`, is not covered (COI-6410).

A refusal gets the one retry with tools offered, then repair, then the receipt. The retry prompt says the member named a
different store and to answer in their words. Seen as COI-6355, trace 2ceec6f5 on f7793a3a (`Store "itemyrock17's Store"
does not exist` over a real `yourock17's Store` shelf). The model's argument value is not logged (telemetry carries
`arg_names` only), so the name is read from the reply.

See [grounding](sirens-echo-grounding.md).
