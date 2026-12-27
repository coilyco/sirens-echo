# Buy or craft, computed in code

A recipe's cost is for one craft and a shop's price is for one unit. Compared bare, 0.50 each looks like it beats 0.96 for four bars, when four bars bought cost 2.00 (COI-5873).

When one turn has read both a `price_recipe` result and a `find_trade` result for the same item, the runtime computes the comparison itself and adds it to the prompt as a system note. The model restates the totals and does not do the arithmetic.

* **Same count and same unit.** The note prices the bought count as the cheapest sell offer times the recipe's yield. It prices the craft with `totalCost` from the cheapest recipe per unit that priced every input, and shows its ingredient and labor parts.
* **Same currency.** A shop price in a currency other than the recipe's reference currency is not compared.
* **One note per item per turn.** It is logged as `buy.craft.computed`.
* **Where.** `internal/community/buyvscraft.go`, wired after each tool round in `proxy.go`.
