---
doc_goal: State what Echo does for SEED, the forum sync and how a member's roles pick a game.
---
# SEED forum sync

Echo reads one Discord forum of businesses and keeps the SEED Notion workspace
current (COI-4222, COI-4124). Its consumer is the Notion workspace, which the
website reads at build time.

It reads post names and tags only. The `Discord` interface holds no verb that
posts or reads a message.

## Settings

All three or none. A partly wired deployment fails at boot.

* `SIRENS_ECHO_SEED_FORUM_ID` - the forum channel. Echo needs to see it.
* `SIRENS_ECHO_SEED_NOTION_TOKEN` - a Notion integration with Read and Update
  content, connected to the SEED inventory page, Industries and Businesses.
* `SIRENS_ECHO_SEED_NOTION_PAGE` - the SEED inventory page.

It runs at startup and every `SIRENS_ECHO_SEED_SYNC_EVERY`. `just seed-sync`
runs it once by hand and writes nothing without `-write`.

## No request ledger

The sync once copied request posts into a "Requests" database. Kai asked for
that data not to be recorded (COI-4277), so nothing reads or writes it now.

## Business categories

Tags starting `category:` or `categories:` map to the Industries row with that
`Forum tag`, else that name. A retired row takes none. The business is the
Businesses row linking the post, else the one with its name. Its `Categories`
become exactly its tags. A post with no mapping tag is left alone. A tag or
post with no row is logged, never created.

## When it fails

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

## See also

* [internal/seedsync](../internal/seedsync/README.md) - the package.
