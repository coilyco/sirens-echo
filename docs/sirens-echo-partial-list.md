# Partial list claims

`grounding.partial_list` refuses a reply that says part of a shelf is "not shown", "omitted" or "left out" when
three things hold. No lookup in the turn was cut by the tool-result bound (`ExecutedTool.Truncated`), the
`find_trade` results held more distinct items than the reply names, and listing the missing items at the reply's own
cost per listed item would have fitted the length limit (1800 less the receipt, floor 400). A reply with no room left
keeps its claim, because saying the rest was left out is then true.

It gets the same one retry with tools offered as the other grounding rules (`model.response.grounding_retry`), then
the repair round. It is not redactable, because removing the claim would leave a short list that reads as complete.

Seen as COI-6354, trace 878e028b: 2 of 14 in-stock lines under "aren't shown in this summary" on a 9623 byte result
that the 16384 byte bound never cut.

See [grounding](sirens-echo-grounding.md).
