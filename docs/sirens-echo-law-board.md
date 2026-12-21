---
doc_goal: Say how the pinned law search board works, who sees a result, where its card pictures come from, and what a deployment must give it.
---
# Law search board

Part of the [laws widget](sirens-echo-law-widget.md) (COI-5677). One standing message sits pinned in a
channel with a **Search laws** button. Any member who may use Echo there presses it, types what the law
should do, and gets the same cards `/law find` gives, each with its full rendered card picture.

## What a member sees

- The button opens a box with one line of words, bounded by `/law find`'s own limit. An empty box
  answers "type what the law should do".
- **The result is visible only to the searcher.** It is the `/law find` reply, so the channel stays
  readable, the board is never pushed out of view, and one member's search touches nobody else's. Jev,
  asked between that, public results, and that with a Share button, put it at 0.55 with confidence
  0.33, and the Share button at 0.44. Share is not built. It would be one more button on the reply.

## One message, pinned

It is an ordinary widget, so the footer marker finds it again after a restart and a copy is swept.
Two keys in the widgets file turn it into the board:

```yaml
- name: law-board
  channel: <the mayors channel's name>
  title: Search the laws
  body: Press the button and describe the law you want.
  action: law-search
  pin: true
```

- `action` adds the button. An existing message without it is edited to carry it. Only `law-search`
  exists, and any other value stops the load.
- `pin` pins the message, once per start, so a person who unpins it is not fought until the next
  restart. Discord needs **Pin Messages** for the bot in that channel. A refusal is logged once, never
  fails the refresh, and is tried again on the next one.

## Where the card picture comes from

Echo draws and stores nothing. `SIRENS_ECHO_LAW_CARD_URL` is a template with one `{key}`, such as
eco-app's `https://<site>/laws/{key}.png`, and a catalog law's result carries that address as its
embed picture. Discord fetches it, so a card that is not there yet shows the text alone. A law a member
added has no key and no card, and keeps its own screenshot. Unset, a law shows its stored screenshot.
A value with no `{key}`, two of them, or no web address stops boot. The card is eco-app's one source,
the `render_law.py` drawing of the catalog law (COI-5348, COI-5676, COI-5709), so the page and the
board show the same picture.

## What a deployment must give it

- `SIRENS_ECHO_CONTENT_WIDGETS` on, the job store's Postgres, and commands on, as for the laws widget.
- The channel inside Echo's access policy, since a button and a box pass the same gates as a command.
- A seeded catalog, and `SIRENS_ECHO_LAW_CARD_URL` if the board is to show cards.
