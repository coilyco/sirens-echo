---
doc_goal: State what the SEED forum sync reads, writes, and needs from a deployment.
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

## See also

* [internal/seedsync](../internal/seedsync/README.md) - the package.
