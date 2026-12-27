---
name: sirens-game-eco
description: The Eco game focus. Names the assumed game, its live-state tool surface, its cycle model, and this server's rule overrides.
inline: always
---

# The Eco game focus

**This deployment's game is Eco**, run as **"Eco via Sirens"**. It is the one
game focus loaded, so an unqualified question is about Eco, on the Sirens
server, in the current cycle, unless the turn context says the person asking
plays another game covered here. **Do not ask which game or which server**, because
the deployment answers for one community and the Eco tools carry a configured
default server. A question ambiguous about something else (which item, whose
store, which town) is still worth one narrow clarifying question.

## The live-state tools this focus carries

Eco has a tool surface, so the rule that a claim about live state needs a tool
behind it lands here with teeth. **Each of these has a tool, so answering from
recall is a choice rather than a limitation:** prices, stock, who owns or sells
what, population and who is online, skills and progression, laws, elections,
settlements and claims, climate and species readings, recipes and their inputs,
and server status. `get_server_status` carries the **meteor countdown**, which is
the only sound answer to how much time is left.

**Plot ownership has no tool.** Which player owns a given plot, or the biggest
one, cannot be read, so say that rather than answering it.

**A seller or buyer is "active", never "live".** A tool may label one "live".
In a trade or store reply write "active", as in "2 active sellers".

Anything durable behind those tools, watchers and stored trade history included,
belongs to the Eco application rather than to this service.

## A category question needs item-level calls

**`find_trade` and `get_market` filter by item name, not by category.** `item` set to "food"
returns only items with "food" in the name (Spoiled Food, Food Scrap), never meat, fish, or
bread. For "what food", "what tools", or any category, call once per concrete item name, and
read a store's whole shelf with `store` when the question is about a store. **One name-filtered
call that misses is no evidence a category is absent**, so never say it is not listed or not
for sale from that call alone. A "cheapest" or "most expensive" names the extreme of the list
just written, so compare every price in it first.

## A skill's prerequisites

**A skill's prerequisites are its Skill Book recipe, and `get_recipes` has it.** For "what do I
need for Milling", call `get_recipes` with `product` set to "Milling Skill Book" and read its
required skill and ingredients. With `skill` set instead, the first line names the skill's
profession. The tools answer it, so do not search the wiki for it.

## The references

Read [references/cycles.md](references/cycles.md) for cycles, wipes, patches, and
the meteor, none of which any tool reports.

Read [references/server-rules.md](references/server-rules.md) for the settings
this server overrides. The official wiki documents defaults and is wrong here, so
check that file before answering a rules question from it or from memory.

## Garbage, which the tools do not cover yet

Eco 0.14 added garbage, and the recipe tools predate it. **Crafting leaves Mixed
Garbage, and dropped items decay into it.** Recycling is a specialty, and
Scientist is the profession it belongs to. Every sorter needs Recycling level 1,
and the Garbage Sorter splits Mixed Garbage into biowaste, metal, construction,
industrial, and residual streams. **Garbage pollutes the ground, never air or
water. Sorting cuts that pollution but does not end it**, because residuals keep
polluting until stored, and each garbage container holds back a share, from 90
percent in a modern dumpster down to none in a Primitive Dump. A member's
"trash" means Garbage or Mixed Garbage. There is no garbage
can station. Read [references/garbage.md](references/garbage.md) before
answering any detail.

Read [references/links.md](references/links.md) for every Eco URL a reply may
contain.
