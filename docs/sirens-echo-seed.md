---
doc_goal: State what the SEED forum sync reads, writes, and needs from a deployment.
---
# SEED forum sync

Echo reads one Discord forum of businesses and keeps the SEED Notion workspace
current (COI-4222, COI-4124). Consumers are the Notion workspace and the
website's `/production/` ledger, which reads Notion at build time.

It only ever reads Discord: the `Discord` interface holds no posting verb.

## Settings

All three or none. A partly wired deployment fails at boot.

* `SIRENS_ECHO_SEED_FORUM_ID` - the forum channel. Echo needs to read it, with
  the Message Content intent.
* `SIRENS_ECHO_SEED_NOTION_TOKEN` - a Notion integration with Read, Update and
  Insert content, connected to the SEED inventory page, Industries and
  Businesses.
* `SIRENS_ECHO_SEED_NOTION_PAGE` - the SEED inventory page.
* `SIRENS_ECHO_SEED_TIMEZONE` - the zone a request is dated in, UTC when unset.
  Match the website's count clock.

It runs at startup and every `SIRENS_ECHO_SEED_SYNC_EVERY`. `just seed-sync`
runs it once by hand and writes nothing without `-write`.

## Request ledger

A person's forum message holding "I request from your business" is a request
post. Each bulleted line under it is one row in the "Requests" database: `Line`,
`Item`, `Business`, `Quantity`, `Date`, `Key` and `Ignore`.

* Item matching ignores plurals and a bracketed size. A line naming no item
  keeps a blank `Item`.
* A fixed `Item` or `Quantity` stays until that line of the post changes.
* `Ignore` hides a row. A line edited out of its post is ignored for you.
* Anyone who can post in the forum can add a row this way.
* The row keyed `last-sync` carries the time of the last full run.

## Business categories

Tags starting `category:` or `categories:` map to the Industries row with that
`Forum tag`, else that name. A retired row takes none. The business is the
Businesses row linking the post, else the one with its name. Its `Categories`
become exactly its tags. A post with no mapping tag is left alone. A tag or
post with no row is logged, never created.

## When it fails

Each failure logs `seed_sync.failed`. The category half and the request half
fail apart. A `403 restricted_resource` on a write means the integration lacks
Update or Insert content. The next run repeats whatever did not land.

## See also

* [internal/seedsync](../internal/seedsync/README.md) - the package.
