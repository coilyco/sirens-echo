# Partial list claims

`grounding.partial_list` refuses a reply that names part of a whole shelf and says it is all (`that's all`,
`nothing else`) or that the rest is hidden (`aren't shown`, `top 25`, `2 of 19 shown`). It runs after the other
grounding rules with the member's message, and fires only when every one of these holds.

* **Requested whole.** The message says every, all, whole, full, entire, complete or everything, and carries none of
  top, main, first, few, some, cheapest, best, biggest, most, just, only. That is how a requested subset ("just the
  top 5") is told apart: it never fires, and an open "what does it sell?" never fires either.
* **Not cut.** No lookup was cut by the tool-result bound (`ExecutedTool.Truncated`), and the result's own
  `forSaleShown` and `wantedShown` read "N of N".
* **Rows unnamed.** The `forSale` or `wanted` rows hold items the reply never names, counted only on a side the reply
  touches. Rows are the recorded live shape (`item`, `price`, `currency`, `quantity`, no store), not the `store`
  plus `itemPretty` offers `stockOffers` reads.
* **Fits.** The unnamed rows, costed from their own name, quantity, price and currency, fit in the room the reply
  leaves under the length limit (1800 less the receipt, floor 400). Otherwise the omission is true and stays.

A refusal gets the one retry with tools offered, then repair, then the receipt. It is not redactable, because
removing the claim leaves a short list that reads as complete. Seen as COI-6354, traces 878e028b, 9b6f06c9 and
ba6c2f34 (2 of 19 lines on a whole result). Fixture: `testdata/eco-find-trade-store-thejaxx.json`.

See [grounding](sirens-echo-grounding.md).
