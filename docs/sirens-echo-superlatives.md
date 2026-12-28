# Superlative claims

`grounding.superlative` (COI-6095) holds a "cheapest", "most expensive", "pays the most", "most stock" or
"carries the most items" claim to the fields the turn's own `find_trade` results carried. It reads both result
shapes: `cheapest[].offers[]` rows and the category `forSale[]`, `wanted[]` and `byStore[]` lists.

## What refuses

- **Cheapest or most expensive food** - a sentence naming an item beside a category word ("cheapest food is
  Beet Campfire Salad 0.34") refuses when another item read, in the same currency, is cheaper (or dearer). A
  store named in the sentence limits the comparison to that store.
- **Cheapest store for one item** - "cheapest Corn is at S" refuses when S holds a worse price than another store.
- **Pays the most** - refuses when the named store's buy price for the item is not the highest buy row read.
- **Most stock** - refuses when the named store's `atStoreQuantity` is not the largest read for that item.
- **Carries the most items** - needs `byStore` (distinct items per store). Without it the claim has no source and
  refuses. With it, the named store must hold the largest `forSaleItems`, or `wantedItems` for a buying claim.

## What passes

A claim the read cannot decide. No item or store named, one currency per side, or a store absent from the data.
The check refutes and never guesses, so a missing row never refuses a claim.

## What happens on a refusal

The rules are redactable, so the block carrying the claim is dropped and the rest of the reply ships.

- **A count contradicts the claim** - `grounding.superlative` retries once with tools. The retry reads the same fields.
- **No count was read** - `grounding.superlative_unsourced` never retries. A find_trade result is cut at 16 KB and
  `byStore` follows `forSale` and `wanted`, so a retry reads the same cut result, repeats its call, and ends in
  the failure notice (trace 5a9c72d4 on f192f94d). The block is dropped, and a one-block reply is refused whole.

## Ranking and scope (COI-6173)

- **An ordinal** ("second biggest with 8 items") must sit where byStore puts that store, ties included.
- **A "biggest sellers" list** must carry each store's own count, in descending order, with no larger store left out.
- **A category "cheapest" or "highest"** ("the cheapest food items ... 0.22") is refused when a priced line in the
  same reply beats the claimed price. A per-row "cheapest 0.2 at <store>" is a claim about that row only.
- **A server-wide question** ("on the server") answered only from store-filtered find_trade reads is refused
  as `grounding.scope`, and retries once with tools toward an item read.

All four are `grounding.ranking` or `grounding.scope`. They are not in `redactableRules`, so a refusal retries
once (scope) or refuses the whole reply, never dropping one block. An ordinal with no byStore read is
`superlative_unsourced`.

Refused and delivered drafts are logged: [draft snippets](sirens-echo-draft-snippets.md).

## Known gaps

Cross-store totals beside one store and get_market history presented as current prices are not checked here.
