# Superlative claims

`grounding.superlative` (COI-6095) holds a "cheapest", "most expensive", "pays the most", "most stock" or
"carries the most items" claim to the fields the turn's own `find_trade` results carried. It reads both result
shapes: `cheapest[].offers[]` rows and the category `forSale[]`, `wanted[]` and `byStore[]` lists.

## What refuses

- **Cheapest or most expensive food** - a sentence naming an item beside a category word ("cheapest food is
  Beet Campfire Salad 0.34") refuses when another item read, in the same currency, is cheaper (or dearer). A
  store named in the sentence limits the comparison to that store.
- **Cheapest store for one item** - "cheapest Corn is at S" refuses when S holds a worse price than another store.
- **One cheapest across currencies** (COI-6428) - a store-wide "cheapest" naming one winner refuses when a
  `find_trade` shelf's `byStore` row lists more than one entry in `currencies`. Shelf rows carry no store or
  side, so they are not offers and the same-currency rule never compares them. A currency reads as a scope
  unless a number precedes it, so "cheapest in reihtnog Credit" scopes a claim and "0.3 reihtnog Credit" is
  only a price unit. Only a sentence naming a shelf item claims a winner, so "no single cheapest exists" never refuses. The reply passes once its cheapest sentences cover two currencies, or any one is scoped
  to a currency. No exchange rate is invented. A named store limits the shelves read, and a claim naming an
  item or category from the offers read keeps its own rule. The retry keeps the rest of the reply and replaces only the cheapest sentence with the cheapest per currency, so the item listing ships. A retry that still fails loses only the claim block.
- **Pays the most** - refuses when the named store's buy price for the item is not the highest buy row read.
- **Most stock** - refuses when the named store's `atStoreQuantity` is not the largest read for that item.
- **Carries the most items** - needs `byStore` (distinct items per store). Without it the claim has no source and
  refuses. With it, the named store must hold the largest `forSaleItems`, or `wantedItems` for a buying claim.

## What passes

A claim the read cannot decide. No item or store named, one currency per side, a single-currency shelf, or a store absent from the data.
The check refutes and never guesses, so a missing row never refuses a claim.

## What happens on a refusal

The rules are redactable, so the block carrying the claim is dropped and the rest of the reply ships.

- **A count contradicts the claim** - `grounding.superlative` retries once with tools. The retry reads the same fields.
- **No count was read** - `grounding.superlative_unsourced` never retries. A find_trade result is cut at 16 KB and
  `byStore` follows `forSale` and `wanted`, so a retry reads the same cut result, repeats its call, and ends in
  the failure notice (trace 5a9c72d4 on f192f94d). The block is dropped, and a one-block reply is refused whole.

Refused and repaired drafts are logged: [draft snippets](sirens-echo-draft-snippets.md).

## Known gaps

A single reply that names one winner and also states the other currency's price in the same sentence
passes, because the sentence covers both currencies. Ranking claims ("second biggest", "Cod 956 followed by Wheat 1051") and get_market history presented as current
prices are not checked here.

Rates stated without a source are refused: [rate claims](sirens-echo-rate-claims.md).
