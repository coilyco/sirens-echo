---
doc_goal: State what Echo keeps current on a timer with no model, and what it does for SEED members.
---
# SEED, and timed surfaces

[Widgets](#widgets) and the SEED forum sync both run on a timer with no model, off unless wired.

## SEED forum sync

Echo reads one Discord forum of businesses and keeps the SEED Notion workspace
current (COI-4222, COI-4124). Its consumer is the Notion workspace, which the
website reads at build time.

It reads post names and tags only. The `Discord` interface holds no verb that
posts or reads a message.

### Settings

All three or none. A partly wired deployment fails at boot.

* `SIRENS_ECHO_SEED_FORUM_ID` - the forum channel. Echo needs to see it.
* `SIRENS_ECHO_SEED_NOTION_TOKEN` - a Notion integration with Read and Update
  content, connected to the SEED inventory page, Industries and Businesses.
* `SIRENS_ECHO_SEED_NOTION_PAGE` - the SEED inventory page.

It runs at startup and every `SIRENS_ECHO_SEED_SYNC_EVERY`. `just seed-sync`
runs it once by hand and writes nothing without `-write`.

### No request ledger

The sync once copied request posts into a "Requests" database. Kai asked for
that data not to be recorded (COI-4277), so nothing reads or writes it now.

### Business categories

Tags starting `category:` or `categories:` map to the Industries row with that
`Forum tag`, else that name. A retired row takes none. The business is the
Businesses row linking the post, else the one with its name. Its `Categories`
become exactly its tags. A post with no mapping tag is left alone. A tag or
post with no row is logged, never created.

### When it fails

Each failure logs `seed_sync.failed`. A `403 restricted_resource` on a write
means the integration lacks Update content. The next run repeats whatever did
not land.

## Member games

Echo covers more than one game, so it reads which of them a member plays from
their server roles and leads with that one (COI-725). Without this a member who
plays one game can read Echo as belonging to the other.

### What it does

* `SIRENS_ECHO_GAME_ROLES` is a comma-separated list of game names. Unset reads no roles.
* A role marks a game when its name carries that name as a whole word, in any
  case. `Eco Player` marks `Eco`, and `Ecology` does not.
* Discord sends the author's role ids with the message. Names come from the
  guild at runtime, so no role id is configured anywhere.
* When the roles mark some listed games and not all, the turn context says which,
  says to lead with them on a question that names no game, and asks for one
  sentence saying every listed game is covered. Otherwise nothing is added.
* Such a turn skips the direct tool-template shortcut, which cannot say either thing.

### What it never does

* **Grant anything.** Admission, tools, and staff posture never read this.
* **Carry role text.** Only the configured game names reach the model, so a
  member's other roles stay out of the prompt and the provider.

A direct message has no member, so it reads no roles. A slash command does not
read them either.

### Trying it without a member

`/v1/turn` and the MCP `turn` tool take `roles`, a list of role names the caller
asserts. It shapes wording only. The `context.rendered` log line counts the games
matched in `member_games`.

## Widgets

A widget is one channel message that Echo keeps current by editing it. No model is involved.
`SIRENS_ECHO_WIDGETS` names a YAML file the deployment owns, or a directory of `*.yaml` files merged
in name order, each with its own `schema:` and `widgets:`. A malformed file stops boot, and a widget
`name` used twice stops it too, across files as well.
[The reference file](widgets.reference.yaml) carries the Eco map. The bot needs View Channel, Send
Messages, Embed Links, and Read Message History there. Give widgets a quiet channel.

* **`name`** marks the message in its footer. **`channel`** is a name or id, looked up in the access
  policy's guilds until it matches, so it may be created after rollout.
* **`every`** is at least 5 minutes, 10 by default. **`title`** and **`url`** head the embed.
* **`image`** is hashed into `?v=<hash>`, so Discord refetches only a changed picture.
* **`source`** is one read, either an [MCP roster](sirens-echo-mcp.md) call (`server`, `tool`,
  `arguments`) or a GET of a JSON document (`url`), never both. The URL comes from this file only.
  A non-200 answer, non-JSON, or a document over `SIRENS_ECHO_WIDGET_SOURCE_BYTES` is a failed
  read. **`body`** and **`rows`** fill `{{dotted.path}}` placeholders from the result's
  `structuredContent` or the document, and `{{path|lines}}` puts a list one item per line. A text-only tool cannot fill a widget. A `body` with no placeholders and no `source` is fixed text. `action: law-search` adds the [law board](sirens-echo-law-board.md)'s button, and `pin: true` pins the message.
* **A list of objects** reads one field of each element, so `{{topItems.pretty}}` joins every
  item's `pretty` from a store's `topItems`, and an empty list prints `none`. One element without
  the field leaves the last message standing. A numeric segment still picks one element.

```yaml
  - name: eco-government
    channel: eco-government
    title: Sirens government
    source: {server: eco-game, tool: get_government}
    body: "Active laws: {{active_laws_count}}"
    rows: {path: titles, line: "{{name}}: {{occupants}}"}
```

A failed call, image, or missing placeholder leaves the last good message standing, and an
unreadable channel history never posts a second copy. An edit happens only when the content changed.
Posts are silent and mention nobody. Tool values carry player-written names, so game markup is
stripped, Discord markdown escaped, and each value kept to one line. Discord refuses further edits
(code 30046) to an old message edited too often, without publishing the number, so a refusal pauses
that widget for an hour. Run one replica per widgets file. The first search after a start reads ten times further back, then deletes this bot's older copies and messages of widgets no longer configured, and none when no widget is configured. A widgets file may list `retire_messages` (channel and message ids), the bot's own past messages deleted at each start until the entry is removed. A widget aimed at a `feed_channels` channel of the access policy writes nothing.

## See also

* [internal/seedsync](../internal/seedsync/README.md) - the package.
