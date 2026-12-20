---
doc_goal: Design how players enter, edit, and find content entirely inside Discord, and what Echo stores and shows back.
---
# Content widgets

Design (COI-5181), read at origin/main aa9b956 and eco-app 7631dae on 2026-12-15. Kai's premise: nobody can be compelled to view the website, and players cannot be
asked to enter anything outside Discord. **No step leaves Discord:** submitting, editing, deleting and finding an
entry each happen in a Discord interaction, images arrive as an upload or attachment, and a link out is only ever an
extra on a card. The first type is the [laws widget](sirens-echo-law-widget.md). The type ranking and the rejected types are on COI-5181.

## What exists today

- **Commands:** `internal/community/command.go` holds one closed set, and `respondToCommand` replies with `Content`
  only, so no embed, component or modal can be sent.
- **Interactions:** `discordintake.go` drops everything but `InteractionApplicationCommand`, so a button, select,
  autocomplete and modal submit are unseen. A queued interaction older than three seconds is dropped, and the claim
  poll defaults to 250ms, so a modal-opening command has under three seconds minus that.
- **Widgets:** `widgets.go` and `widgetrender.go` render one embed from one tool result, and standing widgets edit one
  message on a timer. There is no on-demand form and no input.
- **eco-app:** one POST route, `/page-auth`, files on a volume, and no database.

## Shared interaction contract (with COI-5180)

The output-side seat owns `widgets.go`, `widgetrender.go`, `widgetkeeper.go`, a `source.url` source and a directory
loader. This side owns the interaction layer and new `widgetask.go` and `widgetinput*.go` files, and neither edits the
other's.

- **Ask block.** A widget has standing fields (`channel`, `every`) or an `ask:` block, never both. Parameters use
  `CommandParameter`, so `BindArguments` stays the one authority boundary. `bindAsk(widget, values)` is a pure
  function filling `{{ask.<param>}}`, URL-escaped in `source.url` and `image`, and returns a `Widget`.
- **Reply** carries the embed `renderWidget` built, with its own footer. A slow source answers deferred, then edits.
  - **Layer added here:** intake passes component, modal-submit and autocomplete through. `discordCommands`,
  `interactionArguments` and `LookupCommand` learn one level of subcommand. A `custom_id` is `w:<widget>:<step>:<ref>`
  (100 characters at most), and larger state waits in a draft row with a time limit. The response builder carries
  embeds, components and modals. Discord refuses a modal answering a modal submit, so a second step is a button on the
  ephemeral reply. Each interaction passes the access check and rate limiter a slash command passes.

## Command budget and pacing

Discord allows 100 `CHAT_INPUT` commands per guild and 25 options per command, with one level of groups (read at
discord-api-docs main on 2026-12-15). Echo registers per guild and has six. On-demand widgets share grouped commands:
`/eco` (every query widget, one subcommand each) and `/law`, `/town`, `/guide`, `/roster`, `/build`, `/seed`, each
with `add`, `find`, `mine` and its own verbs. That is thirteen of 100. **A new content type is a subcommand, and a new
top-level command is only for a new area.** Registration is one bulk overwrite
per guild at startup, skipped when the set is unchanged, because Discord limits creates to 200 a day per guild (I did
not confirm how a bulk overwrite counts).

The registered commands join Echo's system prompt, so it can explain them (COI-5557).

Discord publishes no fixed edit rate, so obey the route headers and write less. A standing widget
edits only on change (`widgetUnchanged`), digest and staff-queue widgets debounce at the `every` floor, and one
message per widget is edited in place.

## Query widgets

Each is an eco-app input and the Discord interaction that replaces it, answering with a card from the output-side
seat's source: `/eco item`, `crafting`, `recipes`, `labor-roi`, `trade`, `buy-sell`, `shop-check` and `polluters`,
with autocomplete on item, skill, station and store. The replay feed is staff-only and ephemeral if built, and a
Discord role replaces the page password. The multi-path guides (the `/uses` hub, food restock, demand, arbitrage,
pricing) are left out, which is my reading of what Kai excluded.

## Player-authored content

**Shape every type shares.** One entry is a row with `type`, `area` (settlement, district or cycle), `title`, up to
five typed fields, text, up to three images, `status`, the author and timestamps. Discord caps a modal at five
components, so a type with more fields takes a second step on a button and stays a draft until the last.

- **Submit** opens a Label-wrapped modal: select, radio and checkbox groups for closed sets, File Upload for images.
- **Edit** is a button on every card for its author and staff, opening the same modal prefilled.
- **Delete** is a button with one confirm, soft-deleting.
- **Find** is `/<area> find` with title autocomplete plus a standing index widget per type, paged with **Previous**
  and **Next**. `/<area> mine` lists the caller's entries ephemerally with their buttons.
- **Images** come from the modal upload, or from attachments in a reply in the entry's thread, with the same checks.

**Per type.** Town info (`/town add`, `/town join` for sign-ups, a board per area channel), guide (`/guide add` with
sections, video staying a Discord attachment), roster (`/roster set`, one row per member per cycle), build (`/build
add` and `nominate`, one open nomination per member, staff Accept and Decline buttons), and SEED count (`/seed count
item` with autocomplete since 97 items overflow a select, a required screenshot, a Draft until staff confirm and Echo
writes the Notion row).

## Storage owner

**sirens-echo owns every type but SEED counts**, in the Postgres store it already deploys. SEED counts stay in Notion
because the site builds from it, and Echo holds the submission until staff confirm.

- **Not eco-app:** it has no database, and Echo already holds the submitter's Discord id and roles in every payload.
  Readers are Echo widgets and the capture pipeline, so display needs no website and no new repository.
- **Backup:** the tables live in the `sirens_jobs` database that the nightly restic dump to S3 covers (COI-5200).
- **Images** are re-encoded PNG and JPEG bytes in `content_blobs` keyed by hash, in the same database. One is capped
  by `SIRENS_ECHO_CONTENT_IMAGE_BYTES` (2 MiB) and all by `SIRENS_ECHO_CONTENT_BLOB_TOTAL_BYTES` (100 MiB). A full
  store refuses new pictures with a message. WebP waits on a dependency.

## Moderation and abuse

- **Who submits:** whoever the access policy admits, checked again on a button or modal submit. The admission limiter
  applies first, and each type has a daily cap per member and an open-draft cap in `config.go` via `overridable`.
- **Edit and delete:** the author edits and soft-deletes until an entry is locked, and staff (the roles the access
  policy names) edit, delete, restore and set status. A deleted entry purges after 30 days.
- **Audit:** each change appends actor, time and before and after hashes, plus a line to the deployment's staff channel.
- **Images** come from Discord CDN hosts only, like `attachmentingest.go`, sniffed to PNG, JPEG or WebP, capped
  on size, pixels and count, then re-encoded, which drops metadata and animation.
- **Text** is escaped as `formatWidgetValue` does, mentions off, game rich-text tags stripped, and it never enters a
  model prompt as instruction ([untrusted input](sirens-echo-untrusted-input.md)).

## Build order

Children are filed under COI-5181 as each starts: (1) the interaction layer, (2) the content store with drafts, soft
delete, audit, rate caps and images, (3) shared edit, delete, find and mine, (4) moderation, (5) laws end to end, then
in parallel the other types, the `/eco` subcommands and the index widgets. `bindAsk` lands with the first query.

Open questions for Kai (SEED drafts, staff roles, keeping the submitter id) are on COI-5181.
