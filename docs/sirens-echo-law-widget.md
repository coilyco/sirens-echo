---
doc_goal: Specify the laws widget, the first player-authored content type, from card to search to where a law's data comes from.
---
# Laws widget

Part of [content widgets](sirens-echo-content-widgets.md) (COI-5181), with a [pinned search board](sirens-echo-law-board.md). Laws are type 1 (Kai,
2026-12-15). Players want their hand held finding a law, so search on plain words is the widget, and
`/law add` is how the collection grows. Seed data, from the director's brief and not read by me:
about 100 screenshots from six years of the main Eco Discord's `#law-examples`, a law catalog in
`#eco-chat`, and tested screenshots with PreventGuard verdicts.

## What a card shows

- The **screenshot**, the **transcribed text** in a code fence, a **plain summary** in player words,
  and the **PreventGuard verdict**: `kept` (tested, not repealed), `repealed` with the rule it
  broke, or `untested`.
- A **credit line**: "Posted by <display name> in #<channel>, <date>". A member's own submission is
  credited to them.
- A **version flag**, "May not match the current version", when the posted date is before a cutoff
  or the verdict is `repealed`. A `kept` verdict from the current cycle clears the date flag. The
  cutoff is a config number, a 12-month placeholder Kai can change.
- **Edit** and **Delete** for the author and staff, and **Helped** and **Not it** for everyone,
  which store the query text and law id and no member id. They become labelled pairs for the recall
  test.
- The first 1,000 characters of long text, with **Show full text** replying ephemerally with the
  rest in fences.

## Finding a law

`/law find describe:<plain words>` takes up to 200 characters and defers, since search may exceed
Discord's three seconds. The reply is up to five cards, ephemeral to the caller. "Stop people
cutting trees near town" and "Harvest Prevent" land on the same entries, because the match runs on
player words as well as editor words.

- **Approach.** Postgres full-text and trigram search over the law, with a plain-language layer
  written at ingest and the query expanded into synonyms at search time. Jev picked it from three
  options at 0.98 (confidence 0.97), over embeddings in the Go process (0.00) and a chat model
  ranking candidates (0.02).
- **Why.** Laws are written in editor terms (event, condition, `Prevent`, `Ignore Auth`, species
  lists) that players do not use. So a model writes a second text once per law at ingest: a
  300-character summary and up to ten search phrases, which staff correct with the **Search notes**
  button on the card. Corrected notes are never rewritten by the model. Query-time expansion
  covers words nobody wrote down.
- **Not embeddings yet:** the LiteLLM route list has no embedding route, so it needs deploy work. It
  is the planned upgrade, judged by the same recall test. **Not a model ranking:** it is
  unrepeatable and not checkable by a test.
- **Index.** `tsvector` weights are title and summary A, phrases B, transcribed text C, with
  `pg_trgm` for typos. Whether this Postgres image allows the extension is unconfirmed, and without
  it search runs on full-text alone.
- **Failure.** If expansion fails, the raw description searches alone and the card says so.
- **The model call.** It goes through the bot's own Agent Proxy route, `AGENT_PROXY_URL`, key and
  model, with no tools, bounded by `SIRENS_ECHO_LAW_MODEL_TIMEOUT`. `SIRENS_ECHO_LAW_EXPANDER` turns on
  expansion, which defers the reply, and notes for each law a member saves. `just law-seed -notes`
  writes them for the seeded laws, in `ai_summary` and `ai_phrases`, which a re-seed keeps.
- **Check.** A Go test computes recall at five over 30 or more human-written queries paired with law
  ids a human picked. It reports the number and grades nothing. A **Helped** tap proposes a pair and
  staff accept it.

## The law's source of truth

Kai, 2026-12-15: build on EcoCivicsImportExportMod (thomasfn, release 0.10.0, MIT in the tree at
that tag, which corrects the brief's "no license"). It exports one civic as JSON: `version` as
`[major, minor]`, `type`, `name`, `description`, `managers`, `users`, and a nested `properties`
tree. Echo reads the format and ships none of the mod's code.

- **Stored:** the export JSON verbatim in a `jsonb` column, never hand-edited. Title, summary,
  phrases, transcribed text and verdict are derived or annotated beside it.
- **Rendered:** a pure Go function walks `properties` into readable lines. It is unfinished: I have
  read the converter's shape and no real law file, so it waits for a sample export and falls back to
  the transcribed text on a node it does not know.
- **Imported:** an admin step turns a stored law back into the file `/civics import
  law-<id>.json,<town>` takes. The mod names an operator-only game command, so Echo builds the file
  and a human admin runs it.
- **Screenshot-only laws** stay `unverified` until someone builds the law in game with the mod's
  export.
- **Compatibility:** the mod migrates older files, so Echo stores `version` unchanged and records
  the Eco version. The mod targets Eco 14.0, so an older cycle's file may import with changes, and
  the card already flags age.

## Getting laws in

- **Catalog seed.** The eco-ops law catalog (COI-5179, schema v2, `docs/law-catalog/`) holds law
  shapes with a stable `key`, `title`, `law_text`, a PreventGuard verdict and a `civics.file`
  export. The seed verb reads a checkout from a folder, since eco-ops is private and Echo fetches
  nothing from it. `key` is the external id, so a re-run updates in place. Verdicts map `pass` to
  "ignored by the guard", `keep` to `kept`, `repeal` to `repealed`, and `verified: false` shows as
  not yet seen in game. `current_version: false` sets the version flag. While a variant's
  `civics.status` is `pending-seed`, its `law_text` is the card text and no JSON exists. A
  `systems[]` entry becomes a `law-system` row, and a re-run keeps a status staff set. `just
  law-seed -catalog <checkout>/docs/law-catalog` reports changes, `-write` stores, and `-feedback`
  lists Helped and Not it presses for the recall labellers.
- **Screenshot import.** An operator verb reads a folder of screenshots with a sidecar naming each
  channel, date and display name. Rows land `unverified`, and the verb never touches a player flow.
- **Transcription.** A chat model reads each image, and the card shows the result as transcribed,
  never as the law's own text. Staff correct it. Whether the available routes accept images is
  unconfirmed.
- **Player submission.** `/law add` opens one modal with **Title**, **Kind** (radio), **Law text**,
  **Notes** (which feed the search phrases) and **Screenshots**. A duplicate text hash returns the
  existing entry, and an admin may attach the mod's export JSON in the same upload, which makes it
  the source of truth.
- **Status.** `unverified` on entry, moved to `kept` or `repealed` by a tested verdict or a staff
  tap.

## Turning it on

`SIRENS_ECHO_CONTENT_WIDGETS` is off by default, so merging publishes nothing. It needs commands on
and the job store's Postgres, and a deployment without Postgres registers no widget. The seed is not
a prerequisite for `/law add`. The image ships `sirens-echo-law-seed`, because the Postgres is
ClusterIP only: a one-off Job mounts the catalog at `/law-catalog` (`variants.yaml`,
`civics/*.json`) and reads the DSN from the job store Secret. Run it without `-write` first, since a
missing civics file stops the run. A screenshot the mount lacks is listed as "image left off" while
the rest still seeds.
