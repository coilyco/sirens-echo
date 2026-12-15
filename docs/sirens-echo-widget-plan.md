---
doc_goal: Plan which eco-app content types become Echo Discord widgets, where each posts, what feeds it, what ships first, and what is left out.
---
# Eco content widgets plan

COI-5180. Kai, 2026-12-15: no human will view the website again, so every major content type gets a
widget, except the multi-path guide-style queries. Softened 18:30Z: **build only the first five, at most
three seats at once. Everything else stays planned.** Read at sirens-echo `aa9b956`, eco-app and deploy
`origin/main`. How a widget works: [seed doc](sirens-echo-seed.md#widgets).

## Two kinds

* **Standing** - Echo edits one channel message on an interval. This is the existing widget.
* **On demand** - a member asks for one item, tag, recipe, species, store, day or law and Echo answers
  with a card. Echo has no such mode, and slash commands are a closed compiled set (`JobCommands`).
  The sibling input-side design owns it. It builds the interaction layer first, designed in COI-5181 (`docs/sirens-echo-content-widgets.md`, PR 71). Discord caps an app at
  100 global slash commands, so on-demand widgets share a few grouped commands with a subcommand per
  content type (`/eco item`, `/eco tag`), never one command each.

## Pictures and data

* **Picture** - `https://eco.coilyco.ai/og/fact.png?page=<route>` already draws any route's facts as a
  1200x630 card in eco-app, server side. A standing widget sets it as `image`, so no image code is built.
* **Data** - the facts live at eco-app `/preview/*.json` and `/jobs/api/v1/*`, and only some have an MCP
  tool. A widget `source` calls MCP only, so Echo gains an HTTP JSON source (E1).
* **Pod reach** - not yet confirmed from the Echo pod. The roster already reaches `eco.coilyco.ai/mcp`,
  so the first widget to post settles it.

## Engine builds

* **E1 - HTTP source.** `source.url`, a GET read from the deploy-owned file only, filling `body` and
  `rows` as an MCP call does. Includes COI-4879 (name one field of each object in a list). Also exposes
  the source call and image hash as one function taking a `Widget`, `ToolProvider` and HTTP client, so
  the on-demand layer can call it without a `widgetKeeper`.
* **E2 - widgets directory.** `SIRENS_ECHO_WIDGETS` may name a directory of `*.yaml`, merged, names
  unique. Without it every widget PR appends to one ConfigMap and conflicts.
* **D0 - deploy split.** The ConfigMap built from one file per widget, in coilyco/deploy, after E2.

E1 and E2 share files, so one seat takes E1, E2 and D0 in order.

## Build first (five)

Chosen from Honeycomb, 30 days to 2026-12-15. Echo's own eco tool calls were few (about 50), so this is
a thin signal. #eco-chat is relayed game chat and holds no Echo questions, so "asked most there" is
unmeasured. eco-app counts include web and agent callers, not only members.

* **status** - `eco-status` - `/preview.json`, page `/` - Echo 5 calls and 7 direct answers, eco-app 60.
* **trade** - `eco-trades` - `market.json`, `logistics.json`, `get_trades`, page `/trade` - Echo `find_trade` 13 and `get_trades` 5, eco-app 39.
* **shop check** - `eco-trades` - `stores.json`, page `/uses/shop-check` - Echo `get_stores` 18, eco-app 31. Needs COI-4879.
* **daily** - `eco-status` - `/preview/daily.json`, page `/daily` - eco-app 62.
* **net-negative recipes** - `eco-crafts` - `recipe-roi.json?verdict=negative`, page `/recipes/net-negative` - eco-app 64.

Order: seat 1 runs E1, E2, D0. Seat 2 builds **status** now as an image-only entry in the current
single ConfigMap, which also settles pod reach. When D0 lands, seats take trade, shop check, daily and
net-negative three at a time. Never more than three seats live.

## Refresh intervals

Echo floors `every` at 5 minutes and edits only when the content changed. Discord also refuses edits to
a message older than an hour once edited too often (code 30046, count undisclosed), which pauses that
widget for an hour. So each channel gets a budget, not a default.

* **Rule** - one widget refreshes at most every 10 minutes, and a channel's widgets together stay under
  12 edits an hour. Never lower an interval to make a number look live.
* **eco-status** (status, daily) - 15m and 60m. **eco-trades** (trade, shop check) - 15m each. **eco-crafts** (net-negative) - 30m.
* **Check** - each seat reads `widget.refreshed` and `widget.not_refreshed` for its widget after rollout
  and reports any 30046.

## Planned, not started

Every channel exists in the Sirens guild under `eco-discord-linked`, where members cannot send. No new
channel is needed.

* **climate and region** - `eco-status` - `get_climate`, `get_region`, page `/map`.
* **demand, food, buy and sell, arbitrage, price guide** - `eco-trades` - pages `/uses/demand`, `/uses/food`, `/uses/buy-sell`, `/uses/arbitrage`, `/uses/price`.
* **crafting, items** - `eco-crafts` - `get_crafting_atlas`, `items.json`.
* **professions** - `eco-players` - `/jobs/api/v1/meta` and `specialties`, page `/jobs`.
* **civics, mods, species** - `eco-info` - `civics.json`, `get_government`, `get_mods`, `get_species`.
* **map** - `eco-info` - already live as `eco-map`.

## On-demand cards (sibling, COI-5181)

Each reads the same data and picture as its page, with the asked value in the query.

* **item** - `/item?id`, `show=price|sale|buy|make|used|made`, `item.json`, `price_by_stage`.
* **tag** - `/tag?id`, `tag-prices.json`. eco-app 45 calls.
* **recipe**, **species**, **store**, **day**, **law** - `recipes.json?product=`, `get_species`, `stores.json`, `daily.json?day=`, `law.json?name=`.

## Left out

* **`/recipes`** - the recipe-chain explorer with filters. A multi-path query.
* **`/find`** - free-text search across items and tags.
* **`/wiki`** - guide prose, no live data.
* **`/cycle-14`, `/cycle-14/castle`, `/cycle-14/biodrive`, `/cycle-14/terrace-farms`, `/build-for-splats`** - build guides.
* **`/replay`** - password gated, and nothing public to show.
* **`/uses`** - the hub of the tools above, so it adds no content of its own.

## Contract with the input side (agreed 2026-12-15)

Output side owns `widgets.go`, `widgetrender.go`, `widgetkeeper.go`, `source.url`, the directory
loader and the `og/fact.png` convention. Input side owns `command.go`, `commanddiscord.go`,
`commandregister.go`, `discordintake.go`, `discordconsume.go`, and new `widgetask.go` and
`widgetinput*.go`. Neither edits the other's files.

* A widget carries standing fields (`channel`, `every`) or an `ask:` block (command group, subcommand, parameters), never both.
  The group registers once and each `ask` adds a subcommand, so the app stays far under the 100-command cap.
  `Widget` gains `Ask *WidgetAsk`, and `validate()` stops requiring `channel` and the `every` floor when it is set.
  Whoever builds first adds the field. `WidgetAsk` and its validation live in `widgetask.go`.
* Ask parameters bind through the existing `CommandParameter` schema, so `BindArguments` stays the one authority boundary.
* `bindAsk(widget, values) (Widget, error)` is a pure function in `widgetask.go`. It replaces `{{ask.<param>}}`
  in `source.url` and `image` URL-escaped, and in `source.arguments` and `body` raw. `renderWidget` needs no ask awareness.
* The reply is an interaction embed built by `renderWidget`. The input layer overrides the footer, since
  "Live widget" is wrong for a one-shot. Slow sources use a deferred response then an edit.
* Today only `InteractionApplicationCommand` reaches handlers and replies carry text only. Widening both is the input side's change.

## Done

A widget is done when it posts in its channel. The seat checks with the discord MCP and puts the message
link on its record. A Discord refusal in a channel is a wall it reports, not works around.
