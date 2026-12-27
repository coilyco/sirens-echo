# Buy or craft, computed in code

A recipe's cost is for one craft and a shop's price is for one unit. Compared bare, 0.50 each looks like it beats 0.96 for four bars, when four bars bought cost 2.00 (COI-5873).

When one turn has read a recipe cost and a buy price for the same item, the runtime computes the comparison itself and adds it to the prompt as a system note. The model restates the totals and does not do the arithmetic.

* **Craft side.** A cost block from `price_recipe`, or from `get_recipes` run with `cost`, gives `totalCost` for the cheapest recipe per unit that priced every input, with its ingredient and labor parts. A `get_recipes` recipe with no cost block is priced from the `price_by_stage` results of its ingredients, in ingredients only, and the note says labor is not priced (COI-6106). One unpriced ingredient leaves that recipe out.
* **Buy side.** The cheapest sell offer from `find_trade` wins. With none, the `price_by_stage` result for the item gives the price. A stage named by the player gives that stage's median. Otherwise the price is the middle of the stage medians that traded, with the lowest and highest shown. A note then says crafting or buying wins at every stage median, or that the stages straddle the crafted cost.
* **Same count and same unit.** The note prices the bought count as the unit price times the recipe's yield and shows the per-unit figures beside both totals.
* **Same currency.** A buy price in a currency other than the recipe's reference currency is not compared.
* **One note per item per turn.** It is logged as `buy.craft.computed`.
* **Where.** `internal/community/buyvscraft.go` and `buyvscraft_stage.go`, wired after each tool round in `proxy.go`. Tests read captured eco results under `internal/community/testdata/eco-*.json`.
