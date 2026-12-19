---
doc_goal: Design how players enter, edit, and find content entirely inside Discord, and what Echo stores and shows back.
---
# Content widgets

Design (COI-5181). Build follows in the order at the end, and no section overrides what the code does today.
Kai's premise: nobody can be compelled to view the website, and players cannot be asked to enter anything
anywhere outside Discord.

**Hard requirement: no step leaves Discord.** Submitting, editing, deleting, and finding an entry each
happen in a Discord interaction. No website, external form, OAuth page, or link a player must open. Images
arrive as a Discord upload or attachment. A link out may appear on a card as an extra and is never the way in.

Read at origin/main aa9b956 of this repository and 7631dae of eco-app, on 2026-12-15.

## What exists today

* **Slash commands** - `internal/community/command.go` holds one closed set. Each command submits one job
  kind or answers a notice, and `respondToCommand` replies with `Content` only. No embed, component, or
  modal can be sent.
* **Interactions that reach a handler** - only `InteractionApplicationCommand`.
  `discordintake.go` drops every other type before it reaches the queue, so a button, a select, an
  autocomplete, and a modal submit are all unseen.
* **Time** - a queued interaction older than three seconds is dropped. The queue claim poll defaults to
  250ms, so a modal-opening command has under three seconds, minus that poll, to open the modal.
* **Widgets** - `widgets.go` and `widgetrender.go` render one embed from one tool result. Standing
  widgets edit one channel message on a timer. There is no on-demand form and no input.
* **eco-app** - one POST route, `/page-auth`. Its other inputs are filters. It keeps files on a volume and
  has no database.

## Shared interaction contract (with COI-5180)

Agreed with the output-side seat, which owns `widgets.go`, `widgetrender.go`, `widgetkeeper.go`, a
`source.url` source, and a directory loader. This side owns the interaction layer and new `widgetask.go`
and `widgetinput*.go` files. Neither side edits the other's files.

* **Ask block** - a widget has either standing fields (`channel`, `every`) or an `ask:` block (command,
  subcommand, and parameters), never both. Ask parameters use the existing `CommandParameter` schema, so
  `BindArguments` stays the one authority boundary.
* **Substitution** - `bindAsk(widget, values)` is a pure function that fills `{{ask.<param>}}`, URL-escaped
  in `source.url` and `image`, raw elsewhere because `renderWidget` already escapes. It returns a `Widget`,
  so rendering is unchanged.
* **Reply** - an interaction response carrying the embed `renderWidget` built. This side overrides the
  footer, because "Live widget" is wrong for a one-shot answer. A slow source answers deferred, then edits.
* **Seam asked of the other side** - the source fetch callable without a `widgetKeeper`.

The interaction layer this side adds:

* **Intake and consumer** pass component, modal-submit, and autocomplete interactions through.
* **Subcommands** - `discordCommands`, `interactionArguments`, and `LookupCommand` handle one level of
  subcommand today as none, so each learns it. See [command budget](#command-budget).
* **Routing** - a `custom_id` is `w:<widget>:<step>:<ref>`, at most 100 characters. State too large for it
  waits in a draft row with a time limit.
* **Response builder** carries embeds, components, and modals.
* **Multi-step input** - Discord refuses a modal as the answer to a modal submit. A second step is a
  button on the ephemeral reply to the first.
* **Gate** - each interaction passes the same access check and rate limiter a slash command passes.

## Command budget

Discord allows 100 `CHAT_INPUT` commands per application in the global scope, and the same number per
guild. Echo registers per guild and has six commands today. A command takes 25 options, subcommands
included, and groups nest one level only (`application-commands`, read at discord-api-docs main on
2026-12-15). So on-demand widgets share a few grouped top-level commands:

* `/eco` - every query widget below, one subcommand each.
* `/law`, `/town`, `/guide`, `/roster`, `/build`, `/seed` - one per content type, with `add`, `find`, and
  `mine` as subcommands, plus the type's own (`/build nominate`, `/seed count`, `/town join`).

Seven new top-level commands bring the count to thirteen of 100, and each stays well under the 25
subcommands a command takes. **A new content type is a subcommand, or a group inside an existing command,
and a new top-level command only for a new area.** Staff actions are buttons on a card, not
commands. Registration is one bulk overwrite per guild at startup, and Discord limits command creates to 200
a day per guild, so the build skips the overwrite when the declared set is unchanged. I did not confirm how
Discord counts a bulk overwrite against that limit.

## Refresh and edit pacing

Discord publishes no fixed per-channel message or edit number in the docs I read. Limits arrive as response
headers per route, so the rule is to obey them and to write less. A standing widget is edited only when its
content changed, which `widgetUnchanged` already checks. The digest and staff-queue widgets edit on a change
and debounce at the existing `every` floor, never on a short timer. One message per widget, edited in
place, so a busy channel sees no growth. A burst of submissions makes one edit.

## Query widgets

Every row is an eco-app input surface, the Discord interaction that replaces it, and the card it answers
with. The data source of each card is the output-side seat's call.

* **Item search** (`ItemSearch`, header) - `/eco item name` with autocomplete - the item card
* **Crafting filter** (`Crafting.tsx`) - `/eco crafting q` - matching items, resources, and stations
* **Item timeline filter** (`Item.tsx:677`) - options on `/eco item`: `q`, `actor`, and `kind` (all, craft,
  trade) - the filtered events
* **Recipes search** (`Recipes.tsx`) - `/eco recipes q skill station`, autocomplete on skill and station
* **Net-negative form** (`RecipesNetNegative.tsx`) - `/eco labor-roi calorie_price minute_price` - the table
  with labor added
* **Trade search** (`Trade.tsx`) - `/eco trade q`
* **Buy or sell** (`UsesBuySell`) - `/eco buy-sell item` - cheapest shops and best payers
* **Shop check** (`UsesShopCheck`) - `/eco shop-check store`, autocomplete - prices above or below market
* **Polluters owner select** (`PollutersTable.tsx`) - `/eco polluters owner`
* **Replay filter** (`Replay.tsx`) - no public widget. The feed lists every player action by name and sits
  behind a password. If built, staff role only and ephemeral.
* **Page password** (`PagePassword`) - no widget. A Discord role replaces the gate.

**Multi-path guides left out** - the `/uses` hub and the pages that branch on more than one question:
food restock, demand, arbitrage, and pricing. This is my reading of what Kai excluded and is open question 2.

## Player-authored content

### How the types were ranked

* **Sample** - the 25 pinned messages the Discord search returned for the Eco channels, `#seed-general`, and
  two pinned threads, read at about 18:30 UTC on 2026-12-15 (26 matched, one not returned). I classified
  each by reading it. The rest of the history is not read, so these are pins and not all documentation.
  A pin is what staff chose to keep, and a member cannot pin, so the pins show what players cannot keep
  today.
* **Rule** - an explicit request or loss in the last week ranks first, then pinned count.
* **Pinned counts** - guides and explainers 6 (the integrity videos are 3 messages of one guide), town
  rules, zoning, and sign-ups 5, laws 3, rosters and lists 2, builds 1. The other 8 are staff announcements,
  links, events, one reply, and one forwarded image I could not place.

### Ranked

1. **Law examples** (set first by Kai). Today in `#eco-cycle-16`, between 17:29 and 17:57 UTC, members said laws they had posted
   for later cycles were gone and that no laws channel exists. Kai said she can get hundreds of law
   screenshots from the main Eco Discord and asked for a screenshot of any law that survives. Three of the
   pins are law screenshots in `#eco-mayors`. PreventGuard (COI-5150) already reads a repealed law's text.
2. **Town info.** Five pins: public-building rules, the plot assignment steps, a zoning annotation, and a
   residents-interest list. Each one is a screenshot plus a paragraph a staff member wrote and pinned.
3. **Guides.** Six pins: integrity videos, an onboarding message, a power and copper estimate, and an
   explanation of why plants die. Long text, sometimes media.
4. **Rosters.** The "Job & Skill Selection" thread holds a master list whose author wrote "will update this
   master list as ppl post". One person retypes what members say, which is the case a modal removes.
5. **Builds.** One pin, a beautification proposal with an image. The splat page also tells builders to
   "nominate it in #eco-cycle-16", free text today. A search for "nominate" in `#eco-cycle-16` and
   `#gaming-builders` found nothing, with no second query, so nomination volume is unconfirmed.
6. **SEED market counts.** Not from chat. The counts behind `seed.coilyco.ai/production/` are taken by one
   person on a Mac with OBS, and trade rows are typed from screenshots (`website` `docs/seed-capture.md`).
   Kai's rule that nothing relies on the Mac argues for a second way in.

### Rejected

* **Prices** - the game prices live (`price_by_stage`, `find_trade`), and the 3,090 chat hits for "price" in
  the Eco channels are questions, not documents. A members' price note would go stale.
* **Store and trade listings** - the game owns stores. `#eco-trades` is the game bot's output.
* **Hand posts in `#eco-chat`** - the channel is a relay of in-game chat, so a line there is not a submission.

### The shape every type shares

One entry is a row with: `type`, `area` (settlement, district, or cycle), `title`, up to five typed fields,
text, up to three images, `status`, the author, and timestamps. Five modal components is the Discord cap,
so a type with more than five fields takes a second step on a button, and the entry stays a draft until the
last step.

* **Submit** - a slash subcommand opens the modal. Fields are Label-wrapped. Select, radio, and checkbox
  groups take closed sets. File Upload takes images.
* **Edit** - every card carries an **Edit** button for its author and for staff. It opens the same modal
  prefilled, so editing never needs a search.
* **Delete** - a **Delete** button on the card asks for one confirm, and soft-deletes.
* **Find** - `/<area> find` with autocomplete over title, plus a standing index widget per type in its
  channel. Long entries page with **Previous** and **Next** buttons on one message.
* **Mine** - `/<area> mine` lists the caller's entries ephemerally, each with its Edit and Delete buttons,
  so a member finds their own entry without remembering a name.
* **Images** - the modal's File Upload is the main path. A second path takes attachments from a reply in the
  entry's own thread, for a client that does not show the upload field. Both end in the same checks.

### Per type

* **Law** - the first type, built end to end. See [the laws widget](#the-laws-widget).
* **Town info** - `/town add`. **Title**, **Area**, **Kind** (radio: rule, plot or zone, building, sign-up),
  **Details** (paragraph, 4000), **Map or screenshot** (upload). A standing board per area channel replaces
  the manual pin. A sign-up entry lists members, and `/town join` adds the caller without a modal.
* **Guide** - `/guide add`. **Title**, **Topic** (select), **Summary** (paragraph, 400), **Section 1 body**
  (paragraph, 4000), **Images** (upload). **Add a section** reopens a modal for the next. Sections page on
  one message. Video stays a Discord attachment and is not re-encoded.
* **Roster** - `/roster set`. **Profession** (select, or autocomplete when the list is over 25), **Focus**
  (short), **Availability** (radio: active, starting later, looking). One row per member per cycle. A
  standing widget lists members by profession and edits in place on change.
* **Build** - `/build add`. **Name**, **Settlement** (select), **Location** (short, `x z`), **What to look at**
  (paragraph), **Screenshot** (upload). `/build nominate` marks it for capture. One open nomination per
  member, which is the one-splat rule. Staff queue and Accept or Decline buttons are in Discord.
* **SEED count** - `/seed count item` with autocomplete, since 97 items overflow a select. **Count**,
  **Buy orders**, **Trade rank**, **Traded units**, **Screenshot** (required). Staff confirm in Discord,
  and Echo writes the Notion row. It stays a Draft until then.

## The laws widget

Laws are type 1 (Kai, 2026-12-15). Players will want their hand held finding a law, so search on plain words
is the widget, and `/law add` is how the collection grows. Seed data, from the director's brief and not read by
me: about 100 screenshots from six years of the main Eco Discord's `#law-examples`, a law catalog in
`#eco-chat`, and a set of tested screenshots with PreventGuard verdicts.

### What a card shows

* **Screenshot**, the **transcribed text** in a code fence, a **plain summary** in player words, and the
  **PreventGuard verdict**: `kept` (tested, not repealed), `repealed` with the rule it broke, or `untested`.
* **Credit line** - "Posted by <display name as shown> in #<original channel>, <date>". A member's own
  submission is credited to them.
* **Version flag** - "May not match the current version" when the posted date is before a cutoff, or the
  verdict is `repealed`. A `kept` verdict from the current cycle clears the date flag. The cutoff is a config
  number. I chose 12 months as a placeholder and Kai can change it, because I did not find a stated rule.
* **Buttons** - Edit and Delete for the author and staff, **Helped** and **Not it** for everyone. The last two
  store the query text and the law id and no member id. They become labelled pairs for the recall test below.
* **Long text** - the first 1,000 characters show, and **Show full text** replies ephemerally with the rest
  in fences, split on line breaks like the repeal follow-up.

### Finding a law

`/law find describe:<plain words>` takes up to 200 characters and defers, because the search may use more than
the three seconds Discord gives a first answer. The reply is up to five cards, ephemeral to the caller. A
player who describes "stop people cutting trees near town" and a player who types "Harvest Prevent" both
land on the same entries, because the match runs against player words as well as editor words.

* **Chosen approach** - Postgres full-text and trigram search over the law, with a plain-language layer
  written at ingest, and the query expanded into synonyms at search time. Jev picked it from three options
  with probability 0.98 and confidence 0.97. The others were embeddings in the Go process (0.00) and a chat
  model ranking candidates (0.02).
* **Why** - laws are written in editor terms (event, condition, `Prevent`, `Ignore Auth`, species lists)
  and players do not use those words, so a keyword index over the law text alone misses. The fix is a second
  text a model writes once per law at ingest, in player words: a summary of 300 characters and up to ten
  search phrases, which staff correct. Query-time expansion covers words nobody wrote down.
* **Why not embeddings yet** - the LiteLLM route list I read has no embedding route and Echo has no embeddings
  call, so it needs new deploy work. It is the planned upgrade once a route exists, judged by the same
  recall test.
* **Why not a model ranking** - it puts a model's ordering in front of the player, unrepeatable and not
  checkable by a fixed test.
* **Index** - `tsvector` weights: title and summary A, phrases B, transcribed text C. `pg_trgm` covers typos.
  Whether this Postgres image allows that extension is unconfirmed, and without it search runs on
  full-text alone.
* **Failure** - if the expansion call fails, the raw description searches alone and the card says so.
* **Check** - a Go test computes recall at five over a fixed set of 30 or more human-written queries paired
  with the law ids a human picked. It reports the number and grades nothing. A **Helped** tap proposes a pair
  and staff accept it into the set.

### The law's source of truth

Kai, 2026-12-15: build on EcoCivicsImportExportMod (thomasfn, release 0.10.0, 2026-08-12, MIT `LICENSE` file
in the tree at that tag, which corrects the brief's "no license"). I read `README.md`, `Exporter.cs`, and
`CivicsJsonConverter.cs` at that tag. The mod exports one civic as JSON: `version` as `[major, minor]`,
`type` (the full .NET type name), `name`, `description`, `managers`, `users`, and a nested `properties`
tree. Echo reads the format and ships none of the mod's code, so the licence does not bind Echo either way.

* **Stored** - the export JSON verbatim, in a `jsonb` column, is the law's source of truth. Staff and
  players never edit it by hand. Everything else (title, plain summary, phrases, transcribed text, verdict)
  is derived or annotated beside it.
* **Rendered** - a pure Go function walks `properties` into readable lines for the card. It is unfinished:
  I have read the converter's shape and no real law file, so the walker waits for a sample export (Kai is
  saving them) and falls back to the transcribed text when it meets a node it does not know.
* **Imported** - an admin step turns a stored law back into the file `/civics import law-<id>.json,<town>`
  takes. The mod names an operator-only game command, so Echo builds the file and a human admin runs it.
  Echo never reaches the game server for this.
* **Screenshot-only laws** have no JSON, so they stay `unverified` rows until someone builds the law in game
  with the mod's export, which is how a test-server law gets its JSON and its PreventGuard verdict.
* **Compatibility** - the mod reads `version` and migrates older files, so Echo stores it unchanged and
  records the Eco version the file came from. The mod targets Eco 14.0 and its latest release was built for
  a 14.0.2 beta, so a file from an older cycle may import with changes. The card already flags age.

### Getting laws in

* **Catalog seed** - the eco-ops law catalog (COI-5179, schema v2, `docs/law-catalog/`) holds law shapes, not
  single laws. Each variant has a stable `key`, `title`, `law_text`, a PreventGuard verdict, and a
  `civics.file` export. The seed verb reads a checkout of it from a folder, because eco-ops is private and
  Echo fetches nothing from it. `key` becomes the law's external id, so a re-run updates in place. The verdicts
  map `pass` to "ignored by the guard", `keep` to `kept`, and `repeal` to `repealed`, and `verified: false`
  shows as "from the guard's source, not yet seen in game". `current_version: false` sets the version flag.
  Until a variant's `civics.status` leaves `pending-seed`, its `law_text` is the card text and no JSON exists.
  The seed also stores a source or system screenshot the catalog names, and lists any it left off. `just law-seed -catalog <checkout>/docs/law-catalog` reports what it would change and `-write` stores it, and `-feedback` lists Helped and Not it presses for the recall labellers. A
  catalog `systems[]` entry becomes a `law-system` row, and a re-run keeps a status staff set.
* **Seed import** - an operator verb reads a folder of screenshots with a sidecar file naming the channel,
  date, and display name of each. The verb never touches a player flow, and each row lands as `unverified`.
* **Transcription** - a chat model reads each image, and the card shows the result as transcribed, never as
  the law's own text. The screenshot stays the source and staff correct the text. Whether the available
  routes accept images is unconfirmed.
* **Player submission** - `/law add` opens one modal with **Title**, **Kind** (radio), **Law text**,
  **Notes** (which feed the search phrases), and **Screenshots**. The author's own words become part of the
  search layer, and a duplicate text hash returns the existing entry.
  A player who is an admin may attach the mod's export JSON in the same upload, which makes it the source of truth.
* **Status** - `unverified` on entry. A verdict from the tested set, or a staff tap, moves it to `kept` or
  `repealed`.

## Storage owner

**sirens-echo owns every type but SEED counts**, in the Postgres store it already deploys. SEED counts stay in
Notion because the site builds from it, and Echo holds the pending submission until staff confirm it.

* **Why not eco-app** - it has no database, and its only write route is `/page-auth`. Echo already holds the
  submitter's Discord id and roles in every interaction payload.
* **Display needs no website** - the readers are Echo widgets and the capture pipeline, which reads the
  tailnet-only private listener. eco-app changes nothing.
* **No new repository.** The Postgres, its volume, and any secret roll through coilyco/deploy and Flux.
* **Backup** - the CMS tables live in the `sirens_jobs` database the job store DSN names, which the kserv nightly
  restic dump to S3 already covers (COI-5200, restore proven). No separate database, so no dump-list change.
* **Images** - re-encoded PNG and JPEG bytes sit in `content_blobs` keyed by content hash, in the same
  database, so the nightly dump carries them and no object store is needed. `SIRENS_ECHO_CONTENT_IMAGE_BYTES`
  (2 MiB) caps one, `SIRENS_ECHO_CONTENT_BLOB_TOTAL_BYTES` (100 MiB) caps all of them, so the dump grows by 100 MiB
  at most. A full store refuses new pictures with a message. WebP waits on a dependency.

### Turning it on

`SIRENS_ECHO_CONTENT_WIDGETS` is off by default, so merging the code publishes nothing. It needs commands on and
the job store's Postgres. A deployment with no Postgres registers no widget.

The seed is not a prerequisite for `/law add`. It only fills the catalog, so a player's template is stored and
found without it. The image ships `sirens-echo-law-seed`, because the Postgres is ClusterIP only and the seed has
to run beside it. A one-off Job mounts the catalog at `/law-catalog` (`variants.yaml` and `civics/*.json`) and
reads the DSN from the job store Secret. Run it without `-write` first, since a missing civics file stops the run.
Screenshots are optional, and a file the mount lacks is listed as "image left off" while the rest still seeds.

## Moderation and abuse

* **Who submits** - whoever the access policy admits, through the check slash commands already pass. A
  button and a modal submit are checked again, because the click is not the command.
* **Rate limits** - the admission limiter applies first. Each type has a daily cap per member and a cap on
  open drafts. Numbers live in `config.go` through `overridable`.
* **Edit and delete** - the author edits and soft-deletes while an entry is not locked. Staff edit, delete,
  restore, and set status on any entry from its card. Staff are the roles the access policy names (question 4).
  A deleted entry is kept hidden for 30 days and then purged.
* **Audit** - each change appends actor, time, and before and after hashes. One line goes to a staff channel
  the deployment names, and that channel is where staff correct an entry nobody else can.
* **Images** - fetched from the Discord CDN hosts only, like `attachmentingest.go`. Bytes are sniffed, and
  only PNG, JPEG, and WebP pass. Size, pixel dimensions, and count are capped. A passing image is re-encoded,
  which drops metadata and animation.
* **Text** - escaped as `formatWidgetValue` does, mentions off, game rich-text tags stripped. It never enters
  a model prompt as instruction and stays untrusted if a tool exposes it
  ([untrusted input](sirens-echo-untrusted-input.md)).

## Build order and child records

Foundation first, built in this order, then the first type end to end, then the rest in parallel. Children
are filed under COI-5181 as each is started.

1. **Interaction layer** - intake and consumer pass component, modal-submit, and autocomplete interactions
   through, one-level subcommands, the response builder, and the `custom_id` router.
2. **Content store** - tables, the draft row, soft delete, audit, rate caps, and the image pipeline.
3. **Edit, delete, find, and mine** - the shared card, its buttons, and paging, written once against the
   store with no type in them.
4. **Moderation** - staff role check, status, restore, and the audit line.
5. **Law examples** end to end, as the first type: store rows, `/law add`, the ingest layer, `/law find`, cards.
6. Then in parallel: town info, guides, rosters, builds, SEED counts (blocked on question 3), the `/eco`
   query subcommands, and the standing index widgets. The ask block (`bindAsk`) lands with the first query.

## Open questions only Kai can answer

Sent as one Treehouse page.

1. Answered by COI-5200: Postgres is backed up nightly. How long it is kept stays with that record.
2. Is my reading of the excluded guides right: the `/uses` hub, food, demand, arbitrage, and pricing?
3. May members submit SEED counts as Drafts, and does the Notion integration get Insert content?
4. Which roles are staff for editing and deleting entries?
5. May the submitter's Discord id be stored with each entry, and is deleting it on request the rule?
6. Where do the roughly 100 screenshots land, and do they carry poster names, dates, and channels? Default: a folder with a JSON sidecar.
